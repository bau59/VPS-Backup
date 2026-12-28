package appservice

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/bau59/vps-backup/internal/config"
	"github.com/bau59/vps-backup/internal/model"
	"github.com/bau59/vps-backup/internal/restic"
	"github.com/bau59/vps-backup/internal/securestore"
	"github.com/zalando/go-keyring"
)

func TestDeleteRepositoryLayout(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if empty, err := validateRepositoryLayout(root); !empty || err != nil {
		t.Fatalf("empty repository: %v %v", empty, err)
	}
	for _, name := range []string{"data", "index", "snapshots", "keys", "locks"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "config"), []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	if empty, err := validateRepositoryLayout(root); empty || err != nil {
		t.Fatalf("layout: %v %v", empty, err)
	}
	for _, name := range []string{"unrelated.txt", "locks/" + strings.Repeat("a", 64), "data/unrelated.txt", "keys/file.txt"} {
		f := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.WriteFile(f, []byte("keep"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := validateRepositoryLayout(root); err == nil {
			t.Fatalf("accepted %s", name)
		}
		if err := os.Remove(f); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDeleteRepositoryPath(t *testing.T) {
	dir := t.TempDir()
	profile := model.Profile{ID: "one", StoragePath: dir}
	if _, err := validateDeletionPath(profile, nil); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{dir, filepath.Dir(dir), filepath.Join(dir, "nested")} {
		if _, err := validateDeletionPath(profile, []model.Profile{{ID: "two", StoragePath: p}}); err == nil {
			t.Fatalf("accepted overlapping path %s", p)
		}
	}
	if _, err := validateDeletionPath(model.Profile{StoragePath: filepath.VolumeName(dir) + string(os.PathSeparator)}, nil); err == nil {
		t.Fatal("accepted root")
	}
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(dir, alias); err == nil {
		if _, err := validateDeletionPath(model.Profile{StoragePath: alias}, nil); err == nil {
			t.Fatal("accepted symlink")
		}
		if _, err := validateDeletionPath(profile, []model.Profile{{ID: "two", StoragePath: alias}}); err == nil {
			t.Fatal("accepted alias")
		}
	}
}

func TestDeleteSnapshotOwnership(t *testing.T) {
	for _, tags := range [][]string{nil, {"profile:other"}, {"profile:one", "profile:other"}} {
		if err := validateSnapshotOwnership("one", []restic.Snapshot{{Tags: tags}}); err == nil {
			t.Fatalf("accepted %v", tags)
		}
	}
	if err := validateSnapshotOwnership("one", []restic.Snapshot{{Tags: []string{"profile:one", "run:test"}}}); err != nil {
		t.Fatal(err)
	}
}

func TestDeleteProfileKeepAndLock(t *testing.T) {
	keyring.MockInit()
	dir := t.TempDir()
	marker := filepath.Join(dir, "keep.txt")
	if err := os.WriteFile(marker, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := config.OpenAt(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	s := &AppService{store: store, vault: securestore.New()}
	p := model.Profile{ID: "one", StoragePath: dir, ServerID: "missing"}
	if err := store.UpsertProfile(p); err != nil {
		t.Fatal(err)
	}
	if err := s.vault.Set(p.ID, resticPasswordSecret, "test-password"); err != nil {
		t.Fatal(err)
	}
	backupRunMu.Lock()
	_, lockErr := s.DeleteProfile(p.ID, dir, false)
	backupRunMu.Unlock()
	if lockErr == nil {
		t.Fatal("accepted active operation")
	}
	unlock, err := store.AcquireOperationLock()
	if err != nil {
		t.Fatal(err)
	}
	_, lockErr = s.DeleteProfile(p.ID, dir, false)
	unlock()
	if lockErr == nil {
		t.Fatal("accepted cross-process operation lock")
	}
	if _, err := s.DeleteProfile(p.ID, dir+"wrong", false); err == nil {
		t.Fatal("accepted changed path")
	}
	if _, err := s.DeleteProfile(p.ID, dir, true); err == nil {
		t.Fatal("accepted unrelated file")
	}
	if _, err := s.findProfile(p.ID); err != nil {
		t.Fatal(err)
	}
	warnings, err := s.DeleteProfile(p.ID, dir, false)
	if err != nil || len(warnings) != 1 {
		t.Fatalf("delete: %v %v", warnings, err)
	}
	if _, err := s.findProfile(p.ID); err == nil {
		t.Fatal("profile retained")
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatal(err)
	}
	if _, err := s.vault.Get(p.ID, resticPasswordSecret); err == nil {
		t.Fatal("password retained")
	}
}

func TestDeleteRepositoryRealRestic(t *testing.T) {
	if _, err := restic.BinaryPath(); err != nil {
		t.Skip("Restic not installed")
	}
	keyring.MockInit()
	dir := t.TempDir()
	store, err := config.OpenAt(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	s := &AppService{store: store, vault: securestore.New()}
	p := model.Profile{ID: "one", StoragePath: dir, ServerID: "missing"}
	if err := store.UpsertProfile(p); err != nil {
		t.Fatal(err)
	}
	password := "test-password-only"
	if err := s.vault.Set(p.ID, resticPasswordSecret, password); err != nil {
		t.Fatal(err)
	}
	client, err := restic.New(dir, password)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := client.Init(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := client.BackupStream(ctx, "test.txt", "test", []string{"profile:one"}, func(w io.Writer) error { _, err := io.WriteString(w, "test data"); return err }); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeleteProfile(p.ID, dir, true); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("expected empty directory: %v %v", entries, err)
	}
}

func TestRemoteProfileCacheCleanup(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("VPS is Linux")
	}
	if _, err := exec.LookPath("mountpoint"); err != nil {
		t.Skip("mountpoint not installed")
	}
	home := t.TempDir()
	base := filepath.Join(home, ".cache", "vps-backup", "restic")
	for _, name := range []string{"one", "two"} {
		if err := os.MkdirAll(filepath.Join(base, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := remoteCacheCleanupCommand(home, "../two"); err == nil {
		t.Fatal("accepted traversal")
	}
	command, err := remoteCacheCleanupCommand(home, "one")
	if err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("sh", "-c", command).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if _, err := os.Stat(filepath.Join(base, "one")); !os.IsNotExist(err) {
		t.Fatalf("cache retained: %v", err)
	}
	if _, err := os.Stat(filepath.Join(base, "two")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(base, "two"), filepath.Join(base, "one")); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("sh", "-c", command).Run(); err == nil {
		t.Fatal("accepted symlink")
	}
	if _, err := os.Stat(filepath.Join(base, "two")); err != nil {
		t.Fatal(err)
	}
}
