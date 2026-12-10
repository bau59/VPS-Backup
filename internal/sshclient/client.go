package sshclient

import (
	"bytes"
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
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
		return "", fmt.Errorf("open SSH command session: %w", err)
	}
	defer session.Close()

	var stdout, stderr limitedBuffer
	session.Stdout = &stdout
	session.Stderr = &stderr

	if err := session.Start(command); err != nil {
		return "", fmt.Errorf("start remote command: %w", err)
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
		return fmt.Errorf("open SSH restore session: %w", err)
	}
	defer session.Close()

	stdin, err := session.StdinPipe()
	if err != nil {
		return fmt.Errorf("open remote command stdin: %w", err)
	}
	var stdout, stderr limitedBuffer
	session.Stdout = &stdout
	session.Stderr = &stderr

	if err := session.Start(command); err != nil {
		_ = stdin.Close()
		return fmt.Errorf("start remote restore command: %w", err)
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
		return fmt.Errorf("stream restore data to remote command: %w", streamErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close remote restore input: %w", closeErr)
	}
	if waitErr != nil {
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
