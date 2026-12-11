package sshclient

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

type Config struct {
	Host               string
	Port               int
	Username           string
	AuthMethod         string
	Password           string
	PrivateKeyPath     string
	KeyPassphrase      string
	HostKeyFingerprint string
}

type ServerInfo struct {
	Hostname string
	OS       string
	Arch     string
	UID      string
}

type Entry struct {
	Name       string
	Path       string
	IsDir      bool
	IsSymlink  bool
	Size       int64
	Mode       string
	ModifiedAt time.Time
}

type Client struct {
	client *ssh.Client
}

type HostKeyError struct {
	Fingerprint string
	Changed     bool
}


type TransportError struct {
	Operation string
	Err       error
}

func (e *TransportError) Error() string {
	return fmt.Sprintf("SSH transport failure during %s: %v", e.Operation, e.Err)
}

func (e *TransportError) Unwrap() error {
	return e.Err
}

func IsRetryableTransportError(err error) bool {
	var transportErr *TransportError
	return errors.As(err, &transportErr)
}

func wrapTransportError(operation string, err error) error {
	if isTransportFailure(err) {
		return &TransportError{Operation: operation, Err: err}
	}
	return fmt.Errorf("%s: %w", operation, err)
}

func isTransportFailure(err error) bool {
	var networkErr net.Error
	if errors.As(err, &networkErr) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	var missingExitStatus *ssh.ExitMissingError
	return errors.As(err, &missingExitStatus)
}

func (e *HostKeyError) Error() string {
	if e.Changed {
		return "SSH host key changed; verify the server before accepting the new fingerprint"
	}
	return "SSH host key is not trusted yet"
}

func Dial(cfg Config) (*Client, string, error) {
	if cfg.Host == "" || cfg.Username == "" {
		return nil, "", fmt.Errorf("SSH host and username are required")
	}
	if cfg.Port == 0 {
		cfg.Port = 22
	}

	auth, err := authMethods(cfg)
	if err != nil {
		return nil, "", err
	}

	var observedFingerprint string
	clientConfig := &ssh.ClientConfig{
		User: cfg.Username,
		Auth: auth,
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			observedFingerprint = ssh.FingerprintSHA256(key)
			if cfg.HostKeyFingerprint == "" {
				return &HostKeyError{Fingerprint: observedFingerprint}
			}
			if subtle.ConstantTimeCompare([]byte(observedFingerprint), []byte(cfg.HostKeyFingerprint)) != 1 {
				return &HostKeyError{Fingerprint: observedFingerprint, Changed: true}
			}
			return nil
		},
		Timeout: 10 * time.Second,
	}

	host := strings.TrimPrefix(strings.TrimSuffix(cfg.Host, "]"), "[")
	address := net.JoinHostPort(host, strconv.Itoa(cfg.Port))
	conn, err := (&net.Dialer{Timeout: 10 * time.Second}).Dial("tcp", address)
	if err != nil {
		return nil, "", wrapTransportError("connect to "+address, err)
	}

	if err := conn.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		conn.Close()
		return nil, "", fmt.Errorf("set SSH handshake deadline: %w", err)
	}

	sshConn, channels, requests, err := ssh.NewClientConn(conn, address, clientConfig)
	if err != nil {
		conn.Close()
		if observedFingerprint != "" && (cfg.HostKeyFingerprint == "" ||
			subtle.ConstantTimeCompare([]byte(observedFingerprint), []byte(cfg.HostKeyFingerprint)) != 1) {
			return nil, observedFingerprint, &HostKeyError{
				Fingerprint: observedFingerprint,
				Changed:     cfg.HostKeyFingerprint != "",
			}
		}
		return nil, observedFingerprint, wrapTransportError("SSH handshake", err)
	}
	if err := conn.SetDeadline(time.Time{}); err != nil {
		sshConn.Close()
		return nil, observedFingerprint, fmt.Errorf("clear SSH handshake deadline: %w", err)
	}

	return &Client{client: ssh.NewClient(sshConn, channels, requests)}, observedFingerprint, nil
}

func authMethods(cfg Config) ([]ssh.AuthMethod, error) {
	switch cfg.AuthMethod {
	case "password":
		if cfg.Password == "" {
			return nil, fmt.Errorf("SSH password is required")
		}
		return []ssh.AuthMethod{ssh.Password(cfg.Password)}, nil
	case "private_key":
		if cfg.PrivateKeyPath == "" {
			return nil, fmt.Errorf("SSH private key path is required")
		}
		keyData, err := os.ReadFile(cfg.PrivateKeyPath)
		if err != nil {
			return nil, fmt.Errorf("read SSH private key: %w", err)
		}
		var signer ssh.Signer
		if cfg.KeyPassphrase == "" {
			signer, err = ssh.ParsePrivateKey(keyData)
		} else {
			signer, err = ssh.ParsePrivateKeyWithPassphrase(keyData, []byte(cfg.KeyPassphrase))
		}
		if err != nil {
			return nil, fmt.Errorf("parse SSH private key: %w", err)
		}
		return []ssh.AuthMethod{ssh.PublicKeys(signer)}, nil
	default:
		return nil, fmt.Errorf("unsupported SSH authentication method %q", cfg.AuthMethod)
	}
}

func (c *Client) Inspect() (ServerInfo, error) {
	session, err := c.client.NewSession()
	if err != nil {
		return ServerInfo{}, fmt.Errorf("open SSH session: %w", err)
	}
	defer session.Close()

	output, err := session.CombinedOutput("hostname; uname -s; uname -m; id -u")
	if err != nil {
		return ServerInfo{}, fmt.Errorf("inspect remote server: %w: %s", err, strings.TrimSpace(string(output)))
	}

	lines := strings.Split(strings.TrimSpace(string(output)), "\n")
	if len(lines) < 4 {
		return ServerInfo{}, fmt.Errorf("unexpected server information response")
	}
	return ServerInfo{
		Hostname: strings.TrimSpace(lines[0]),
		OS:       strings.TrimSpace(lines[1]),
		Arch:     strings.TrimSpace(lines[2]),
		UID:      strings.TrimSpace(lines[3]),
	}, nil
}

func (c *Client) ListDir(remotePath string) ([]Entry, error) {
	if remotePath == "" {
		remotePath = "/"
	}
	if !path.IsAbs(remotePath) {
		return nil, fmt.Errorf("remote path must be absolute")
	}
	remotePath = path.Clean(remotePath)

	client, err := sftp.NewClient(c.client)
	if err != nil {
		return nil, fmt.Errorf("open SFTP subsystem: %w", err)
	}
	defer client.Close()

	items, err := client.ReadDir(remotePath)
	if err != nil {
		return nil, fmt.Errorf("read remote directory %s: %w", remotePath, err)
	}

	result := make([]Entry, 0, len(items))
	for _, item := range items {
		result = append(result, Entry{
			Name:       item.Name(),
			Path:       path.Join(remotePath, item.Name()),
			IsDir:      item.IsDir(),
			IsSymlink:  item.Mode()&os.ModeSymlink != 0,
			Size:       item.Size(),
			Mode:       item.Mode().String(),
			ModifiedAt: item.ModTime().UTC(),
		})
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].IsDir != result[j].IsDir {
			return result[i].IsDir
		}
		return strings.ToLower(result[i].Name) < strings.ToLower(result[j].Name)
	})
	return result, nil
}

func (c *Client) RunCommand(ctx context.Context, command string) (string, error) {
	if strings.TrimSpace(command) == "" {
		return "", fmt.Errorf("remote command is required")
	}
	session, err := c.client.NewSession()
	if err != nil {
		return "", wrapTransportError("open SSH command session", err)
	}
	defer session.Close()

	var stdout, stderr limitedBuffer
	session.Stdout = &stdout
	session.Stderr = &stderr

	if err := session.Start(command); err != nil {
		return "", wrapTransportError("start remote command", err)
	}
	stopCancel := context.AfterFunc(ctx, func() {
		_ = session.Close()
	})
	waitErr := session.Wait()
	stopCancel()

	if err := ctx.Err(); err != nil {
		return "", err
	}
	if waitErr != nil {
		if isTransportFailure(waitErr) {
			return "", wrapTransportError("wait for remote command", waitErr)
		}
		message := strings.TrimSpace(stderr.String())
		if message == "" {
			return "", fmt.Errorf("remote command failed: %w", waitErr)
		}
		return "", fmt.Errorf("remote command failed: %w: %s", waitErr, message)
	}
	return stdout.String(), nil
}

func (c *Client) RunCommandWithInput(ctx context.Context, command string, stream func(io.Writer) error) error {
	if strings.TrimSpace(command) == "" {
		return fmt.Errorf("remote command is required")
	}
	if stream == nil {
		return fmt.Errorf("remote command input stream is required")
	}

	session, err := c.client.NewSession()
	if err != nil {
		return wrapTransportError("open SSH restore session", err)
	}
	defer session.Close()

	stdin, err := session.StdinPipe()
	if err != nil {
		return wrapTransportError("open remote command stdin", err)
	}
	var stdout, stderr limitedBuffer
	session.Stdout = &stdout
	session.Stderr = &stderr

	if err := session.Start(command); err != nil {
		_ = stdin.Close()
		return wrapTransportError("start remote restore command", err)
	}
	stopCancel := context.AfterFunc(ctx, func() {
		_ = session.Close()
	})

	streamErr := stream(stdin)
	if streamErr != nil {
		_ = session.Close()
	}
	closeErr := stdin.Close()
	waitErr := session.Wait()
	stopCancel()

	if err := ctx.Err(); err != nil {
		return err
	}
	if streamErr != nil {
		return wrapTransportError("stream restore data to remote command", streamErr)
	}
	if closeErr != nil {
		return wrapTransportError("close remote restore input", closeErr)
	}
	if waitErr != nil {
		if isTransportFailure(waitErr) {
			return wrapTransportError("wait for remote restore command", waitErr)
		}
		message := strings.TrimSpace(stderr.String())
		if message == "" {
			return fmt.Errorf("remote restore command failed: %w", waitErr)
		}
		return fmt.Errorf("remote restore command failed: %w: %s", waitErr, message)
	}
	return nil
}

func (c *Client) StreamCommand(ctx context.Context, command string, destination io.Writer) error {
	if strings.TrimSpace(command) == "" {
		return fmt.Errorf("remote command is required")
	}
	if destination == nil {
		return fmt.Errorf("remote command destination is required")
	}

	session, err := c.client.NewSession()
	if err != nil {
		return wrapTransportError("open SSH stream session", err)
	}
	defer session.Close()

	stdout, err := session.StdoutPipe()
	if err != nil {
		return fmt.Errorf("open remote command stdout: %w", err)
	}
	var stderr limitedBuffer
	session.Stderr = &stderr

	if err := session.Start(command); err != nil {
		return wrapTransportError("start remote stream command", err)
	}
	stopCancel := context.AfterFunc(ctx, func() {
		_ = session.Close()
	})

	_, copyErr := io.Copy(destination, stdout)
	if copyErr != nil {
		_ = session.Close()
	}
	waitErr := session.Wait()
	stopCancel()

	if err := ctx.Err(); err != nil {
		return err
	}
	if copyErr != nil {
		return wrapTransportError("copy remote command stream", copyErr)
	}
	if waitErr != nil {
		if isTransportFailure(waitErr) {
			return wrapTransportError("wait for remote stream command", waitErr)
		}
		message := strings.TrimSpace(stderr.String())
		if message == "" {
			return fmt.Errorf("remote stream command failed: %w", waitErr)
		}
		return fmt.Errorf("remote stream command failed: %w: %s", waitErr, message)
	}
	return nil
}


func (c *Client) UploadFile(ctx context.Context, remotePath string, data []byte, mode os.FileMode) error {
	if !path.IsAbs(remotePath) || strings.ContainsAny(remotePath, string([]byte{0, 10, 13})) {
		return fmt.Errorf("remote upload path must be absolute")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	client, err := sftp.NewClient(c.client)
	if err != nil {
		return wrapTransportError("open SFTP upload session", err)
	}
	stopCancel := context.AfterFunc(ctx, func() { _ = client.Close() })
	defer func() {
		stopCancel()
		_ = client.Close()
	}()

	if err := client.MkdirAll(path.Dir(remotePath)); err != nil {
		return wrapTransportError("create remote upload directory", err)
	}
	random := make([]byte, 8)
	if _, err := rand.Read(random); err != nil {
		return fmt.Errorf("generate remote upload temporary name: %w", err)
	}
	temporaryPath := remotePath + ".tmp-" + hex.EncodeToString(random)
	file, err := client.OpenFile(temporaryPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC)
	if err != nil {
		return wrapTransportError("create remote temporary file", err)
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = client.Remove(temporaryPath)
		}
	}()

	for len(data) > 0 {
		if err := ctx.Err(); err != nil {
			_ = file.Close()
			return err
		}
		written, writeErr := file.Write(data)
		if writeErr != nil {
			_ = file.Close()
			return wrapTransportError("write remote temporary file", writeErr)
		}
		if written == 0 {
			_ = file.Close()
			return io.ErrShortWrite
		}
		data = data[written:]
	}
	if err := file.Chmod(mode); err != nil {
		_ = file.Close()
		return wrapTransportError("set remote file permissions", err)
	}
	if err := file.Close(); err != nil {
		return wrapTransportError("close remote temporary file", err)
	}
	if _, err := client.Stat(remotePath); err == nil {
		if err := client.Remove(remotePath); err != nil {
			return wrapTransportError("replace remote file", err)
		}
	}
	if err := client.Rename(temporaryPath, remotePath); err != nil {
		return wrapTransportError("install remote file", err)
	}
	cleanup = false
	return nil
}

func (c *Client) RemoveFile(remotePath string) error {
	if !path.IsAbs(remotePath) || strings.ContainsAny(remotePath, string([]byte{0, 10, 13})) {
		return fmt.Errorf("remote file path must be absolute")
	}
	client, err := sftp.NewClient(c.client)
	if err != nil {
		return wrapTransportError("open SFTP session", err)
	}
	defer client.Close()
	if err := client.Remove(remotePath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return wrapTransportError("remove remote file", err)
	}
	return nil
}

type Forward struct {
	listener net.Listener
	local    string
	ctx      context.Context
	cancel   context.CancelFunc
	workers  sync.WaitGroup
}

func (c *Client) ForwardLocal(ctx context.Context, localAddress string) (*Forward, error) {
	if strings.TrimSpace(localAddress) == "" {
		return nil, fmt.Errorf("local forwarding address is required")
	}
	listener, err := c.client.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, wrapTransportError("request SSH reverse port forwarding", err)
	}
	forwardContext, cancel := context.WithCancel(ctx)
	forward := &Forward{
		listener: listener,
		local:    localAddress,
		ctx:      forwardContext,
		cancel:   cancel,
	}
	forward.workers.Add(1)
	go forward.accept()
	return forward, nil
}

func (f *Forward) RemoteAddress() string {
	return f.listener.Addr().String()
}

func (f *Forward) accept() {
	defer f.workers.Done()
	for {
		remote, err := f.listener.Accept()
		if err != nil {
			if f.ctx.Err() != nil {
				return
			}
			continue
		}
		f.workers.Add(1)
		go f.proxy(remote)
	}
}

func (f *Forward) proxy(remote net.Conn) {
	defer f.workers.Done()
	local, err := net.DialTimeout("tcp", f.local, 5*time.Second)
	if err != nil {
		_ = remote.Close()
		return
	}
	defer remote.Close()
	defer local.Close()

	finished := make(chan struct{}, 2)
	go func() {
		_, _ = io.Copy(local, remote)
		finished <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(remote, local)
		finished <- struct{}{}
	}()
	select {
	case <-finished:
	case <-f.ctx.Done():
	}
	_ = remote.Close()
	_ = local.Close()
	<-finished
}

func (f *Forward) Close() error {
	if f == nil {
		return nil
	}
	f.cancel()
	err := f.listener.Close()
	f.workers.Wait()
	if err != nil && !errors.Is(err, net.ErrClosed) {
		return err
	}
	return nil
}

type limitedBuffer struct {
	buffer bytes.Buffer
}

func (b *limitedBuffer) Write(value []byte) (int, error) {
	originalLength := len(value)
	const maxOutput = 1 << 20
	remaining := maxOutput - b.buffer.Len()
	if remaining > 0 {
		if len(value) > remaining {
			value = value[:remaining]
		}
		_, _ = b.buffer.Write(value)
	}
	return originalLength, nil
}

func (b *limitedBuffer) String() string {
	return b.buffer.String()
}

func (c *Client) Close() error {
	return c.client.Close()
}
