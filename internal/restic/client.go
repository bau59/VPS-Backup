package restic

import (
	"bytes"
	"strconv"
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

type BackupSummary struct {
 TotalBytes int64 `json:"total_bytes_processed"`
 TotalFiles int64 `json:"total_files_processed"`
 AddedBytes int64 `json:"data_added"`
 PackedBytes int64 `json:"data_added_packed"`
}

type Snapshot struct {
 Summary *BackupSummary `json:"summary,omitempty"`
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

// UnlockStale removes only locks Restic considers stale.
func (c *Client) UnlockStale(ctx context.Context) error {
	_, err := c.run(ctx, "unlock")
	return err
}

func (c *Client) Check(ctx context.Context) error {
	_, err := c.run(ctx, "check")
	return err
}

type Stats struct {
	TotalSize int64 `json:"total_size"`
	TotalFileCount int64 `json:"total_file_count"`
	SnapshotsCount int `json:"snapshots_count"`
}

type ForgetSummary struct {
	Remove []Snapshot `json:"remove"`
	Keep []Snapshot `json:"keep"`
}

func (c *Client) CheckReadDataSubset(ctx context.Context, subset string) error {
	subset = strings.TrimSpace(subset)
	if subset == "" { subset = "5%" }
	if subset == "structure" { return c.Check(ctx) }
	if subset == "all" {
		_, err := c.run(ctx, "check", "--read-data")
		return err
	}
	if strings.Contains(subset, "/") {
		parts := strings.Split(subset, "/")
		if len(parts) != 2 { return fmt.Errorf("read data subset must use n/t notation") }
		n, errN := strconv.Atoi(parts[0])
		total, errTotal := strconv.Atoi(parts[1])
		if errN != nil || errTotal != nil || n < 1 || total < 1 || n > total || total > 256 {
			return fmt.Errorf("read data subset n/t values must be positive, n <= t, and t <= 256")
		}
	} else {
		if !strings.HasSuffix(subset, "%") { return fmt.Errorf("read data subset must be all, n/t, or a percentage such as 5%%") }
		value := strings.TrimSuffix(subset, "%")
		percentage, err := strconv.ParseFloat(value, 64)
		if err != nil || percentage <= 0 || percentage > 100 { return fmt.Errorf("read data subset percentage must be greater than 0 and at most 100") }
	}
	_, err := c.run(ctx, "check", "--read-data-subset", subset)
	return err
}

func (c *Client) Stats(ctx context.Context) (Stats, error) {
	output, err := c.run(ctx, "stats", "--mode", "raw-data", "--json")
	if err != nil { return Stats{}, err }
	var result Stats
	if err := json.Unmarshal(output, &result); err != nil {
		return Stats{}, fmt.Errorf("decode Restic repository statistics: %w", err)
	}
	return result, nil
}

const retentionLockRetry = "30m"

func retentionCommandArgs(command string, args ...string) []string {
	commandArgs := []string{"--retry-lock", retentionLockRetry, command}
	return append(commandArgs, args...)
}

func (c *Client) Forget(ctx context.Context, args ...string) ([]byte, error) {
	commandArgs := retentionCommandArgs("forget", "--json")
	commandArgs = append(commandArgs, args...)
	return c.run(ctx, commandArgs...)
}

func (c *Client) Prune(ctx context.Context) error {
	_, err := c.run(ctx, retentionCommandArgs("prune")...)
	return err
}

func ParseForgetSummary(output []byte) (ForgetSummary, error) {
	type forgetGroup struct {
		Remove []Snapshot `json:"remove"`
		Keep []Snapshot `json:"keep"`
	}
	var groups []forgetGroup
	if err := json.Unmarshal(output, &groups); err == nil {
		summary := ForgetSummary{Remove: []Snapshot{}, Keep: []Snapshot{}}
		for _, group := range groups {
			summary.Remove = append(summary.Remove, group.Remove...)
			summary.Keep = append(summary.Keep, group.Keep...)
		}
		return summary, nil
	}
	var single forgetGroup
	if err := json.Unmarshal(output, &single); err == nil {
		return ForgetSummary{Remove: single.Remove, Keep: single.Keep}, nil
	}
	return ForgetSummary{}, fmt.Errorf("decode Restic forget JSON: unexpected output")
}

func (c *Client) Dump(ctx context.Context, snapshotID, filename string) ([]byte, error) {
	var output limitedBuffer
	if err := c.DumpTo(ctx, snapshotID, filename, &output); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}

func (c *Client) DumpTo(ctx context.Context, snapshotID, filename string, destination io.Writer) error {
	if !validSnapshotID(snapshotID) {
		return fmt.Errorf("invalid Restic snapshot ID")
	}
	if !validRepositoryFilename(filename) {
		return fmt.Errorf("invalid Restic snapshot filename")
	}
	if destination == nil {
		return fmt.Errorf("Restic dump destination is required")
	}

	cmd := c.command(ctx, "dump", snapshotID, filepath.ToSlash(filename))
	var stderr limitedBuffer
	cmd.Stdout = destination
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return commandError("dump "+filename, err, stderr.String())
	}
	return nil
}

func (c *Client) DumpArchiveTo(ctx context.Context, snapshotID, sourcePath string, destination io.Writer) error {
	if !validSnapshotID(snapshotID) {
		return fmt.Errorf("invalid Restic snapshot ID")
	}
	if !filepath.IsAbs(sourcePath) || strings.ContainsAny(sourcePath, string([]byte{0, 10, 13})) {
		return fmt.Errorf("Restic archive source path must be absolute")
	}
	if destination == nil {
		return fmt.Errorf("Restic dump destination is required")
	}
	cmd := c.command(ctx, "dump", "--archive", "tar", snapshotID, filepath.ToSlash(sourcePath))
	var stderr limitedBuffer
	cmd.Stdout = destination
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return commandError("dump archive "+sourcePath, err, stderr.String())
	}
	return nil
}

func validSnapshotID(value string) bool {
	if len(value) < 8 || len(value) > 64 {
		return false
	}
	for _, char := range value {
		if !((char >= '0' && char <= '9') || (char >= 'a' && char <= 'f')) {
			return false
		}
	}
	return true
}

func validRepositoryFilename(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" || filepath.IsAbs(value) || strings.ContainsAny(value, string([]byte{0, 10, 13})) {
		return false
	}
	for _, segment := range strings.Split(strings.ReplaceAll(value, "\\", "/"), "/") {
		if segment == "" || segment == "." || segment == ".." {
			return false
		}
	}
	clean := filepath.Clean(value)
	return clean != "." && clean != ".." && !strings.HasPrefix(clean, ".."+string(filepath.Separator))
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

	args := []string{"backup", "--json", "--host", host, "--stdin", "--stdin-filename", filepath.ToSlash(filename)}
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
	var stdout BackupOutput
	var stderr limitedBuffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		stdin.Close()
		return Snapshot{}, fmt.Errorf("start Restic backup: %w", err)
	}

	streamErr := stream(stdin)
	if streamErr != nil {
		c.abortBackup(cmd, stdin)
		if message := strings.TrimSpace(stderr.String()); message != "" {
			return Snapshot{}, fmt.Errorf("read remote backup source: %w; Restic: %s", streamErr, message)
		}
		return Snapshot{}, fmt.Errorf("read remote backup source: %w", streamErr)
	}

	closeErr := stdin.Close()
	if closeErr != nil {
		c.abortBackup(cmd, stdin)
		return Snapshot{}, fmt.Errorf("close Restic input: %w", closeErr)
	}

	if err := cmd.Wait(); err != nil {
		return Snapshot{}, commandError("backup", err, stderr.String())
	}

	snapshot, err := stdout.Snapshot()
	if err != nil {
		return Snapshot{}, err
	}
	return snapshot, nil
}

func (c *Client) abortBackup(cmd *exec.Cmd, stdin io.Closer) {
	_ = cmd.Process.Kill()
	_ = stdin.Close()
	_ = cmd.Wait()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, _ = c.run(ctx, "unlock")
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
	var result BackupOutput
	if _, err := result.Write(output); err != nil {
		return Snapshot{}, err
	}
	return result.Snapshot()
}

type BackupStatus struct {
	BytesDone   int64
	TotalBytes  int64
	FilesDone   int64
	TotalFiles  int64
	PercentDone float64
	DataAdded   int64
}

type BackupOutput struct {
 summary *BackupSummary
	pending    []byte
	snapshotID string
	parseErr   error
	onStatus   func(BackupStatus)
}

func NewBackupOutput(onStatus func(BackupStatus)) *BackupOutput {
	return &BackupOutput{onStatus: onStatus}
}

func (w *BackupOutput) Write(value []byte) (int, error) {
	originalLength := len(value)
	if w.parseErr != nil {
		return originalLength, nil
	}
	w.pending = append(w.pending, value...)
	for {
		index := bytes.IndexByte(w.pending, '\n')
		if index < 0 {
			if len(w.pending) > outputLimit {
				w.parseErr = fmt.Errorf("Restic JSON output line exceeds %d bytes", outputLimit)
				w.pending = nil
			}
			break
		}
		line := append([]byte(nil), bytes.TrimSpace(w.pending[:index])...)
		w.pending = append(w.pending[:0], w.pending[index+1:]...)
		w.parseLine(line)
		if w.parseErr != nil {
			w.pending = nil
			break
		}
	}
	return originalLength, nil
}

func (w *BackupOutput) parseLine(line []byte) {
	if len(line) == 0 {
		return
	}
	var event struct {
		MessageType string  `json:"message_type"`
		SnapshotID  string  `json:"snapshot_id"`
		BytesDone   int64   `json:"bytes_done"`
		TotalBytes  int64   `json:"total_bytes"`
		FilesDone   int64   `json:"files_done"`
		TotalFiles  int64   `json:"total_files"`
		PercentDone float64 `json:"percent_done"`
		DataAdded   int64   `json:"data_added"`
	}
	if err := json.Unmarshal(line, &event); err != nil {
		return
	}
	if event.SnapshotID != "" {
		w.snapshotID = event.SnapshotID
	}
	if event.MessageType == "status" && w.onStatus != nil {
		w.onStatus(BackupStatus{
			BytesDone: event.BytesDone,
			TotalBytes: event.TotalBytes,
			FilesDone: event.FilesDone,
			TotalFiles: event.TotalFiles,
			PercentDone: event.PercentDone,
		})
	}
	if event.MessageType == "summary" {
 var summary BackupSummary
 if json.Unmarshal(line, &summary)==nil { w.summary=&summary }
 }
 if event.MessageType == "summary" && w.onStatus != nil {
		w.onStatus(BackupStatus{DataAdded: event.DataAdded})
	}
}

func (w *BackupOutput) Snapshot() (Snapshot, error) {
	if w.parseErr != nil {
		return Snapshot{}, fmt.Errorf("read Restic backup result: %w", w.parseErr)
	}
	if len(w.pending) > 0 {
		w.parseLine(bytes.TrimSpace(w.pending))
	}
	if w.snapshotID == "" {
		return Snapshot{}, fmt.Errorf("Restic completed without returning a snapshot ID")
	}
	shortID := w.snapshotID
	if len(shortID) > 8 {
		shortID = shortID[:8]
	}
	return Snapshot{ID: w.snapshotID, ShortID: shortID, Summary: w.summary}, nil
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
