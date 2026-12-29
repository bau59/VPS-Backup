package restic

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseBackupSnapshot(t *testing.T) {
	output := strings.Join([]string{
		`{"message_type":"status","percent_done":0.5}`,
		`{"message_type":"summary","snapshot_id":"0123456789abcdef"}`,
	}, string(rune(10)))
	snapshot, err := parseBackupSnapshot([]byte(output))
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.ID != "0123456789abcdef" || snapshot.ShortID != "01234567" {
		t.Fatalf("unexpected snapshot: %#v", snapshot)
	}
}

func TestBackupOutputReportsProgressAndAddedBytes(t *testing.T) {
	var statuses []BackupStatus
	writer := NewBackupOutput(func(status BackupStatus) {
		statuses = append(statuses, status)
	})
	statusLine := []byte(`{"message_type":"status","bytes_done":512,"total_bytes":1024,"files_done":2,"total_files":4,"percent_done":0.5}`)
	summaryLine := []byte(`{"message_type":"summary","snapshot_id":"0123456789abcdef","data_added":128}`)
	payload := append(statusLine, '\n')
	payload = append(payload, summaryLine...)
	_, err := writer.Write(payload)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Snapshot(); err != nil {
		t.Fatal(err)
	}
	if len(statuses) != 2 || statuses[0].BytesDone != 512 || statuses[0].TotalBytes != 1024 || statuses[1].DataAdded != 128 {
		t.Fatalf("unexpected backup status events: %#v", statuses)
	}
}

func TestParseBackupSnapshotRequiresSnapshotID(t *testing.T) {
	if _, err := parseBackupSnapshot([]byte(`{"message_type":"summary"}`)); err == nil {
		t.Fatal("expected missing snapshot ID error")
	}
}

func TestRepositoryExists(t *testing.T) {
	root := t.TempDir()
	client, err := NewWithBinary("restic", root, "test-password")
	if err != nil {
		t.Fatal(err)
	}
	if client.RepositoryExists() {
		t.Fatal("empty directory must not be a repository")
	}
	if err := os.WriteFile(filepath.Join(root, "config"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if !client.RepositoryExists() {
		t.Fatal("repository config file was not detected")
	}
}

func TestInitRejectsNonEmptyDirectory(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "existing.txt"), []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	client, err := NewWithBinary("restic", root, "test-password")
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Init(context.Background()); err == nil || !strings.Contains(err.Error(), "not empty") {
		t.Fatalf("Init() error = %v, want non-empty directory error", err)
	}
}

func TestBackupStreamRejectsUnsafeFilenameBeforeStartingProcess(t *testing.T) {
	client, err := NewWithBinary("missing-restic-executable", t.TempDir(), "test-password")
	if err != nil {
		t.Fatal(err)
	}
	for _, filename := range []string{"", "../outside", "/absolute/path"} {
		if _, err := client.BackupStream(context.Background(), filename, "test-server", nil, func(_ io.Writer) error {
			t.Fatal("stream callback must not run for invalid filename")
			return nil
		}); err == nil {
			t.Fatalf("BackupStream(%q) expected validation error", filename)
		}
	}
}

func TestResticInitAndStreamBackup(t *testing.T) {
	client := newIntegrationClient(t)
	if err := client.Init(context.Background()); err != nil {
		t.Fatalf("Init() error = %v", err)
	}

	snapshot, err := client.BackupStream(
		context.Background(),
		"items/test/payload.txt",
		"test-server",
		[]string{"test", "kind:file"},
		func(destination io.Writer) error {
			_, err := io.WriteString(destination, "streamed backup payload")
			return err
		},
	)
	if err != nil {
		t.Fatalf("BackupStream() error = %v", err)
	}
	if snapshot.ID == "" {
		t.Fatal("backup returned an empty snapshot ID")
	}

	snapshots, err := client.Snapshots(context.Background())
	if err != nil {
		t.Fatalf("Snapshots() error = %v", err)
	}
	if len(snapshots) != 1 {
		t.Fatalf("snapshot count = %d, want 1", len(snapshots))
	}
	if !containsTestTag(snapshots[0].Tags, "test") {
		t.Fatalf("snapshot tags = %#v, want test", snapshots[0].Tags)
	}
	if snapshots[0].Hostname != "test-server" {
		t.Fatalf("snapshot hostname = %q, want test-server", snapshots[0].Hostname)
	}
	payload, err := client.Dump(context.Background(), snapshot.ID, "items/test/payload.txt")
	if err != nil {
		t.Fatalf("Dump() error = %v", err)
	}
	if string(payload) != "streamed backup payload" {
		t.Fatalf("Dump() payload = %q", payload)
	}

	if _, err := client.Forget(context.Background(), "--keep-last", "1"); err != nil {
		t.Fatalf("Forget() with retry-lock error = %v", err)
	}
	if err := client.Prune(context.Background()); err != nil {
		t.Fatalf("Prune() with retry-lock error = %v", err)
	}
}

func TestUnlockStalePreservesSnapshots(t *testing.T) {
	client := newIntegrationClient(t)
	ctx := context.Background()
	if err := client.Init(ctx); err != nil {
		t.Fatal(err)
	}
	snapshot, err := client.BackupStream(ctx, "test.txt", "test", nil, func(w io.Writer) error {
		_, err := io.WriteString(w, "test data")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := client.UnlockStale(ctx); err != nil {
		t.Fatal(err)
	}
	snapshots, err := client.Snapshots(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshots) != 1 || snapshots[0].ID != snapshot.ID {
		t.Fatalf("unexpected snapshots after unlock: %#v", snapshots)
	}
}

func TestResticDoesNotCreateSnapshotWhenSourceStreamFails(t *testing.T) {
	client := newIntegrationClient(t)
	if err := client.Init(context.Background()); err != nil {
		t.Fatalf("Init() error = %v", err)
	}

	_, err := client.BackupStream(
		context.Background(),
		"items/test/incomplete.tar",
		"test-server",
		[]string{"test", "kind:file"},
		func(destination io.Writer) error {
			_, writeErr := io.WriteString(destination, "partial payload")
			if writeErr != nil {
				return writeErr
			}
			return fmt.Errorf("simulated remote stream failure")
		},
	)
	if err == nil || !strings.Contains(err.Error(), "simulated remote stream failure") {
		t.Fatalf("BackupStream() error = %v, want source stream failure", err)
	}

	snapshots, err := client.Snapshots(context.Background())
	if err != nil {
		t.Fatalf("Snapshots() error = %v", err)
	}
	if len(snapshots) != 0 {
		t.Fatalf("snapshot count = %d, want 0 after failed source stream", len(snapshots))
	}
}

func newIntegrationClient(t *testing.T) *Client {
	t.Helper()
	binary, err := BinaryPath()
	if err != nil {
		t.Skipf("bundled Restic is unavailable: %v", err)
	}
	client, err := NewWithBinary(binary, filepath.Join(t.TempDir(), "repository"), "correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func containsTestTag(tags []string, expected string) bool {
	for _, tag := range tags {
		if tag == expected {
			return true
		}
	}
	return false
}

func TestDumpRejectsInvalidSnapshotAndFilename(t *testing.T) {
	client, err := NewWithBinary("missing-restic-executable", t.TempDir(), "test-password")
	if err != nil {
		t.Fatal(err)
	}
	for _, testCase := range []struct {
		snapshotID string
		filename   string
	}{
		{snapshotID: "--help", filename: "items/test/payload.tar"},
		{snapshotID: strings.Repeat("a", 64), filename: "items/../outside"},
		{snapshotID: strings.Repeat("a", 64), filename: "/absolute/path"},
	} {
		if err := client.DumpTo(context.Background(), testCase.snapshotID, testCase.filename, io.Discard); err == nil {
			t.Fatalf("DumpTo(%q, %q) expected validation error", testCase.snapshotID, testCase.filename)
		}
	}
}

func TestParseForgetSummaryGroups(t *testing.T) {
	output := []byte(`[
		{"host":"backup","paths":["/srv"],"keep":[{"id":"keep-1","short_id":"keep-1","time":"2026-12-01T00:00:00Z"}],"remove":[{"id":"remove-1","short_id":"remove-1","time":"2026-11-01T00:00:00Z"}]},
		{"host":"backup","paths":["/etc"],"keep":[{"id":"keep-2","short_id":"keep-2","time":"2026-12-02T00:00:00Z"}],"remove":[]}
	]`)
	summary, err := ParseForgetSummary(output)
	if err != nil { t.Fatal(err) }
	if len(summary.Remove) != 1 || summary.Remove[0].ID != "remove-1" { t.Fatalf("unexpected remove list: %#v", summary.Remove) }
	if len(summary.Keep) != 2 { t.Fatalf("keep count = %d, want 2", len(summary.Keep)) }
}

func TestParseForgetSummaryRejectsInvalidJSON(t *testing.T) {
	if _, err := ParseForgetSummary([]byte("not json")); err == nil { t.Fatal("expected invalid JSON error") }
}

func TestRetentionCommandArgsRetryRepositoryLock(t *testing.T) {
	for _, testCase := range []struct {
		name    string
		command string
		args    []string
		want    []string
	}{
		{
			name: "forget",
			command: "forget",
			args: []string{"--json", "--keep-last", "5"},
			want: []string{"--retry-lock", "30m", "forget", "--json", "--keep-last", "5"},
		},
		{
			name: "prune",
			command: "prune",
			want: []string{"--retry-lock", "30m", "prune"},
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			got := retentionCommandArgs(testCase.command, testCase.args...)
			if strings.Join(got, " ") != strings.Join(testCase.want, " ") {
				t.Fatalf("retentionCommandArgs() = %q, want %q", got, testCase.want)
			}
		})
	}
}

func TestCheckReadDataSubsetValidation(t *testing.T) {
	client, err := NewWithBinary("missing-restic-executable", t.TempDir(), "password")
	if err != nil { t.Fatal(err) }
	for _, value := range []string{"0%", "101%", "0/5", "6/5", "allx"} {
		if err := client.CheckReadDataSubset(context.Background(), value); err == nil { t.Fatalf("expected invalid subset %q", value) }
	}
}
