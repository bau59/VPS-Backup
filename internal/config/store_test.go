package config

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/bau59/vps-backup/internal/model"
)

func TestStorePersistsServersAndProfiles(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "settings", "config.json")
	store, err := OpenAt(filename)
	if err != nil {
		t.Fatalf("OpenAt() error = %v", err)
	}

	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	server := model.Server{
		ID:                 "server-1",
		Name:               "production",
		Host:               "192.0.2.10",
		Port:               22,
		Username:           "backup",
		AuthMethod:         model.AuthPrivateKey,
		HostKeyFingerprint: "SHA256:example",
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	profile := model.Profile{
		ID:              "profile-1",
		Name:            "production",
		IncludePaths:    []string{"/etc", "/home"},
		ExcludePatterns: []string{"*.log"},
		CreatedAt:       now,
		UpdatedAt:       now,
	}

	if err := store.UpsertServer(server); err != nil {
		t.Fatalf("UpsertServer() error = %v", err)
	}
	if err := store.UpsertProfile(profile); err != nil {
		t.Fatalf("UpsertProfile() error = %v", err)
	}

	reopened, err := OpenAt(filename)
	if err != nil {
		t.Fatalf("reopen config error = %v", err)
	}
	doc := reopened.Snapshot()
	if len(doc.Servers) != 1 || doc.Servers[0].Name != "production" {
		t.Fatalf("unexpected servers: %#v", doc.Servers)
	}
	if len(doc.Profiles) != 1 || len(doc.Profiles[0].IncludePaths) != 2 {
		t.Fatalf("unexpected profiles: %#v", doc.Profiles)
	}
	if _, err := os.Stat(filename); err != nil {
		t.Fatalf("config file missing: %v", err)
	}
}

func TestStoreDeleteOperations(t *testing.T) {
	store, err := OpenAt(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()
	if err := store.UpsertServer(model.Server{ID: "s1", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertProfile(model.Profile{ID: "p1", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteServer("s1"); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteProfile("p1"); err != nil {
		t.Fatal(err)
	}

	doc := store.Snapshot()
	if len(doc.Servers) != 0 || len(doc.Profiles) != 0 {
		t.Fatalf("delete did not persist: %#v", doc)
	}
}

func TestStoreCapsAndReturnsNewestOperationsFirst(t *testing.T) {
	store, err := OpenAt(filepath.Join(t.TempDir(), "config.json"))
	if err != nil { t.Fatal(err) }
	seed := make([]model.OperationLog, 510)
	for i := range seed {
		seed[i] = model.OperationLog{ID: fmt.Sprint(i), Kind: "backup", StartedAt: time.Unix(int64(i), 0)}
	}
	if err := store.update(func(doc *Document) error { doc.Operations = seed; return nil }); err != nil { t.Fatal(err) }
	if err := store.AppendOperation(model.OperationLog{ID:"510",Kind:"backup",StartedAt:time.Unix(510,0)}); err != nil { t.Fatal(err) }
	operations := store.Operations(3)
	if len(operations) != 3 || operations[0].ID != "510" || operations[2].ID != "508" {
		t.Fatalf("unexpected operation order: %#v", operations)
	}
	if got := len(store.Snapshot().Operations); got != 500 { t.Fatalf("stored operation count = %d, want 500", got) }
}

func TestStoreUpdatesMergeAcrossInstances(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "config.json")
	first, err := OpenAt(filename)
	if err != nil { t.Fatal(err) }
	second, err := OpenAt(filename)
	if err != nil { t.Fatal(err) }
	if err := first.AppendOperation(model.OperationLog{ID:"first",Kind:"backup"}); err != nil { t.Fatal(err) }
	if err := second.AppendOperation(model.OperationLog{ID:"second",Kind:"restore"}); err != nil { t.Fatal(err) }
	if err := first.Reload(); err != nil { t.Fatal(err) }
	operations := first.Operations(10)
	if len(operations) != 2 { t.Fatalf("operation count = %d, want 2",len(operations)) }
	if operations[0].ID != "second" || operations[1].ID != "first" { t.Fatalf("operation order = %#v",operations) }
}

func TestBackupCheckpointSurvivesReopenAndOtherWrites(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "config.json")
	first, err := OpenAt(filename)
	if err != nil { t.Fatal(err) }
	second, err := OpenAt(filename)
	if err != nil { t.Fatal(err) }
	checkpoint := model.BackupCheckpoint{RunID:"run1",Fingerprint:"plan1",StartedAt:time.Now().UTC(),Snapshots:map[string]string{"items/db.sql":"snapshot1"}}
	if err := first.SaveBackupCheckpoint("profile",checkpoint); err != nil { t.Fatal(err) }
	if err := second.AppendOperation(model.OperationLog{ID:"op1"}); err != nil { t.Fatal(err) }
	reopened, err := OpenAt(filename)
	if err != nil { t.Fatal(err) }
	got := reopened.Snapshot().PendingBackups["profile"]
	if got.RunID != checkpoint.RunID || got.Fingerprint != checkpoint.Fingerprint || got.Snapshots["items/db.sql"] != "snapshot1" { t.Fatalf("checkpoint lost: %#v",got) }
	if err := reopened.DeleteBackupCheckpoint("profile"); err != nil { t.Fatal(err) }
	if err := first.Reload(); err != nil { t.Fatal(err) }
	if _, ok := first.Snapshot().PendingBackups["profile"]; ok { t.Fatal("checkpoint not deleted") }
}

func TestOperationLockExcludesAnotherStore(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "config.json")
	a, err := OpenAt(filename)
	if err != nil { t.Fatal(err) }
	b, err := OpenAt(filename)
	if err != nil { t.Fatal(err) }
	unlock, err := a.AcquireOperationLock()
	if err != nil { t.Fatal(err) }
	if other, err := b.AcquireOperationLock(); err == nil {
		other()
		unlock()
		t.Fatal("second operation acquired the same lock")
	}
	unlock()
	unlock, err = b.AcquireOperationLock()
	if err != nil { t.Fatal(err) }
	unlock()
}
