package restserver

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bau59/vps-backup/internal/restic"
)

func TestRestServerAcceptsResticBackendWrites(t *testing.T) {
	binary, err := restic.BinaryPath()
	if err != nil {
		t.Skipf("bundled Restic is unavailable: %v", err)
	}
	password := "correct horse battery staple"
	repositoryPath := filepath.Join(t.TempDir(), "repository")
	client, err := restic.NewWithBinary(binary, repositoryPath, password)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := client.Init(ctx); err != nil {
		t.Fatalf("initialize local repository: %v", err)
	}

	server, err := Start(ctx, repositoryPath)
	if err != nil {
		if strings.Contains(err.Error(), "not bundled") {
			t.Skipf("bundled rest-server is unavailable: %v", err)
		}
		t.Fatal(err)
	}
	defer server.Close()

	command := exec.CommandContext(ctx, binary,
		"-r", "rest:"+server.URL(),
		"backup", "--stdin", "--stdin-filename", "test/payload.txt",
		"--host", "test-source",
	)
	command.Env = append(os.Environ(),
		"RESTIC_PASSWORD="+password,
		"RESTIC_CACHE_DIR="+filepath.Join(t.TempDir(), "cache"),
	)
	command.Stdin = strings.NewReader("incremental REST backend payload")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("write through REST backend: %v: %s", err, output)
	}

	snapshots, err := client.Snapshots(ctx)
	if err != nil {
		t.Fatalf("read local repository after REST backup: %v", err)
	}
	if len(snapshots) != 1 {
		t.Fatalf("local snapshot count = %d, want 1", len(snapshots))
	}
	payload, err := client.Dump(ctx, snapshots[0].ID, "test/payload.txt")
	if err != nil {
		t.Fatalf("read REST-written payload locally: %v", err)
	}
	if string(payload) != "incremental REST backend payload" {
		t.Fatalf("REST-written payload = %q", payload)
	}
}
