package binutil

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestInstallConcurrent(t *testing.T) {
	directory := t.TempDir()
	data := []byte("test executable payload")
	const workers = 32

	start := make(chan struct{})
	paths := make(chan string, workers)
	errors := make(chan error, workers)
	var group sync.WaitGroup

	for i := 0; i < workers; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			<-start
			path, err := Install(directory, "restic", data)
			if err != nil {
				errors <- err
				return
			}
			paths <- path
		}()
	}
	close(start)
	group.Wait()
	close(paths)
	close(errors)

	for err := range errors {
		t.Errorf("Install() error = %v", err)
	}
	var installedPath string
	for path := range paths {
		if installedPath == "" {
			installedPath = path
		}
		if path != installedPath {
			t.Errorf("Install() returned different paths: %q and %q", installedPath, path)
		}
	}
	if installedPath == "" {
		t.Fatal("Install() returned no path")
	}
	if filepath.Dir(installedPath) != directory {
		t.Fatalf("binary path = %q, want directory %q", installedPath, directory)
	}
	installed, err := os.ReadFile(installedPath)
	if err != nil {
		t.Fatalf("read installed binary: %v", err)
	}
	if sha256.Sum256(installed) != sha256.Sum256(data) {
		t.Fatal("installed binary content does not match source")
	}
}
