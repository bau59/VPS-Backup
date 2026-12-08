package restic

import (
	"context"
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
		if _, err := client.BackupStream(context.Background(), filename, nil, func(_ io.Writer) error {
			t.Fatal("stream callback must not run for invalid filename")
			return nil
		}); err == nil {
			t.Fatalf("BackupStream(%q) expected validation error", filename)
		}
	}
}
