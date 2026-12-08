package restic

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const outputLimit = 4 << 20

type Client struct {
	binary     string
	repository string
	password   string
	cacheDir   string
}

type Snapshot struct {
	ID       string    `json:"id"`
	ShortID  string    `json:"short_id"`
	Time     time.Time `json:"time"`
	Hostname string    `json:"hostname"`
	Username string    `json:"username"`
	Tags     []string  `json:"tags"`
	Paths    []string  `json:"paths"`
}

func New(repository, password string) (*Client, error) {
	binary, err := BinaryPath()
	if err != nil {
		return nil, err
	}
	return NewWithBinary(binary, repository, password)
}

func NewWithBinary(binary, repository, password string) (*Client, error) {
	if strings.TrimSpace(binary) == "" {
		return nil, fmt.Errorf("Restic executable is required")
	}
	if strings.TrimSpace(repository) == "" {
		return nil, fmt.Errorf("Restic repository path is required")
	}
	if password == "" {
		return nil, fmt.Errorf("Restic repository password is required")
	}
	cacheRoot, err := os.UserCacheDir()
	if err != nil {
		return nil, fmt.Errorf("resolve user cache directory: %w", err)
	}
	cacheDir := filepath.Join(cacheRoot, "vps-backup", "restic-cache")
	if err := os.MkdirAll(cacheDir, 0700); err != nil {
		return nil, fmt.Errorf("create Restic cache directory: %w", err)
	}
	return &Client{
		binary:     binary,
		repository: filepath.Clean(repository),
		password:   password,
		cacheDir:   cacheDir,
	}, nil
}

func (c *Client) Version(ctx context.Context) (string, error) {
	output, err := c.run(ctx, "version")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(output)), nil
}

func (c *Client) RepositoryExists() bool {
	info, err := os.Stat(filepath.Join(c.repository, "config"))
	return err == nil && info.Mode().IsRegular()
}

func (c *Client) Init(ctx context.Context) error {
	if err := os.MkdirAll(c.repository, 0700); err != nil {
		return fmt.Errorf("create Restic repository directory: %w", err)
	}
	if c.RepositoryExists() {
		return fmt.Errorf("Restic repository is already initialized")
	}
	entries, err := os.ReadDir(c.repository)
	if err != nil {
		return fmt.Errorf("inspect Restic repository directory: %w", err)
	}
	if len(entries) != 0 {
		return fmt.Errorf("Restic repository directory is not empty")
	}
	if _, err := c.run(ctx, "init"); err != nil {
		return err
	}
	return nil
}

func (c *Client) Snapshots(ctx context.Context) ([]Snapshot, error) {
	output, err := c.run(ctx, "snapshots", "--json")
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(output)) == 0 {
		return []Snapshot{}, nil
	}
	var snapshots []Snapshot
	if err := json.Unmarshal(output, &snapshots); err != nil {
		return nil, fmt.Errorf("decode Restic snapshots: %w", err)
	}
	if snapshots == nil {
		snapshots = []Snapshot{}
	}
	return snapshots, nil
}

func (c *Client) Check(ctx context.Context) error {
	_, err := c.run(ctx, "check")
	return err
}

func (c *Client) BackupStream(
	ctx context.Context,
	filename string,
	host string,
	tags []string,
	stream func(io.Writer) error,
) (Snapshot, error) {
	filename = strings.TrimSpace(filename)
	if filename == "" || filepath.IsAbs(filename) || strings.Contains(filename, "..") {
		return Snapshot{}, fmt.Errorf("Restic stdin filename must be a safe relative path")
	}
	if stream == nil {
		return Snapshot{}, fmt.Errorf("backup stream source is required")
	}
	host = strings.TrimSpace(host)
	if host == "" || strings.ContainsAny(host, string([]byte{0, 13, 10})) {
		return Snapshot{}, fmt.Errorf("Restic snapshot host is required")
	}

	args := []string{"backup", "--json", "--quiet", "--host", host, "--stdin", "--stdin-filename", filepath.ToSlash(filename)}
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		if tag == "" || strings.ContainsAny(tag, string([]byte{0, 13, 10})) {
			return Snapshot{}, fmt.Errorf("invalid Restic snapshot tag")
		}
		args = append(args, "--tag", tag)
	}

	cmd := c.command(ctx, args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return Snapshot{}, fmt.Errorf("open Restic stdin: %w", err)
	}
	var stdout, stderr limitedBuffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		stdin.Close()
		return Snapshot{}, fmt.Errorf("start Restic backup: %w", err)
	}

	streamErr := stream(stdin)
	if streamErr != nil {
		_ = cmd.Process.Kill()
		_ = stdin.Close()
		_ = cmd.Wait()
		if message := strings.TrimSpace(stderr.String()); message != "" {
			return Snapshot{}, fmt.Errorf("read remote backup source: %w; Restic: %s", streamErr, message)
		}
		return Snapshot{}, fmt.Errorf("read remote backup source: %w", streamErr)
	}

	closeErr := stdin.Close()
	if closeErr != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return Snapshot{}, fmt.Errorf("close Restic input: %w", closeErr)
	}

	if err := cmd.Wait(); err != nil {
		return Snapshot{}, commandError("backup", err, stderr.String())
	}

	snapshot, err := parseBackupSnapshot(stdout.Bytes())
	if err != nil {
		return Snapshot{}, err
	}
	return snapshot, nil
}

func (c *Client) run(ctx context.Context, args ...string) ([]byte, error) {
	cmd := c.command(ctx, args...)
	var stdout, stderr limitedBuffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, commandError(strings.Join(args, " "), err, stderr.String())
	}
	return stdout.Bytes(), nil
}

func (c *Client) command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, c.binary, args...)
	env := make([]string, 0, len(os.Environ())+3)
	for _, item := range os.Environ() {
		if strings.HasPrefix(item, "RESTIC_") {
			continue
		}
		env = append(env, item)
	}
	env = append(env,
		"RESTIC_REPOSITORY="+c.repository,
		"RESTIC_PASSWORD="+c.password,
		"RESTIC_CACHE_DIR="+c.cacheDir,
	)
	cmd.Env = env
	return cmd
}

func commandError(operation string, err error, stderr string) error {
	message := strings.TrimSpace(stderr)
	if message == "" {
		return fmt.Errorf("Restic %s: %w", operation, err)
	}
	return fmt.Errorf("Restic %s: %w: %s", operation, err, message)
}

func parseBackupSnapshot(output []byte) (Snapshot, error) {
	scanner := bufio.NewScanner(bytes.NewReader(output))
	scanner.Buffer(make([]byte, 4096), outputLimit)
	var snapshot Snapshot
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var event struct {
			MessageType string `json:"message_type"`
			SnapshotID  string `json:"snapshot_id"`
		}
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			continue
		}
		if event.SnapshotID != "" {
			snapshot.ID = event.SnapshotID
		}
	}
	if err := scanner.Err(); err != nil {
		return Snapshot{}, fmt.Errorf("read Restic backup result: %w", err)
	}
	if snapshot.ID == "" {
		return Snapshot{}, fmt.Errorf("Restic completed without returning a snapshot ID")
	}
	if len(snapshot.ID) > 8 {
		snapshot.ShortID = snapshot.ID[:8]
	} else {
		snapshot.ShortID = snapshot.ID
	}
	return snapshot, nil
}

type limitedBuffer struct {
	buffer bytes.Buffer
}

func (b *limitedBuffer) Write(value []byte) (int, error) {
	originalLength := len(value)
	remaining := outputLimit - b.buffer.Len()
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

func (b *limitedBuffer) Bytes() []byte {
	return b.buffer.Bytes()
}
