package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/bau59/vps-backup/internal/model"
)

type Document struct {
	Version  int            `json:"version"`
	Servers  []model.Server `json:"servers"`
	Profiles []model.Profile `json:"profiles"`
	Operations []model.OperationLog `json:"operations"`
	PendingBackups map[string]model.BackupCheckpoint `json:"pendingBackups,omitempty"`
}

type Store struct {
	mu       sync.RWMutex
	filename string
	document Document
}

func Open() (*Store, error) {
	root, err := os.UserConfigDir()
	if err != nil {
		return nil, fmt.Errorf("resolve user config directory: %w", err)
	}
	return OpenAt(filepath.Join(root, "vps-backup", "config.json"))
}

func OpenAt(filename string) (*Store, error) {
	store := &Store{
		filename: filename,
		document: Document{
			Version:  1,
			Servers:  []model.Server{},
			Profiles: []model.Profile{},
			Operations: []model.OperationLog{},
		},
	}

	data, err := os.ReadFile(filename)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("read configuration: %w", err)
		}
		if err := store.write(store.document); err != nil {
			return nil, err
		}
		return store, nil
	}

	if err := json.Unmarshal(data, &store.document); err != nil {
		return nil, fmt.Errorf("decode configuration %s: %w", filename, err)
	}
	if store.document.Version != 1 {
		return nil, fmt.Errorf("unsupported configuration version %d", store.document.Version)
	}
	if store.document.Servers == nil {
		store.document.Servers = []model.Server{}
	}
	if store.document.Profiles == nil {
		store.document.Profiles = []model.Profile{}
	}
	if store.document.Operations == nil {
		store.document.Operations = []model.OperationLog{}
	}
	return store, nil
}

func (s *Store) Snapshot() Document {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return clone(s.document)
}

func (s *Store) UpsertServer(server model.Server) error {
	return s.update(func(doc *Document) error {
		for i := range doc.Servers {
			if doc.Servers[i].ID == server.ID {
				doc.Servers[i] = server
				return nil
			}
		}
		doc.Servers = append(doc.Servers, server)
		return nil
	})
}

func (s *Store) DeleteServer(id string) error {
	return s.update(func(doc *Document) error {
		for i := range doc.Servers {
			if doc.Servers[i].ID == id {
				doc.Servers = append(doc.Servers[:i], doc.Servers[i+1:]...)
				break
			}
		}
		return nil
	})
}

func (s *Store) UpsertProfile(profile model.Profile) error {
	return s.update(func(doc *Document) error {
		for i := range doc.Profiles {
			if doc.Profiles[i].ID == profile.ID {
				doc.Profiles[i] = profile
				return nil
			}
		}
		doc.Profiles = append(doc.Profiles, profile)
		return nil
	})
}

func (s *Store) DeleteProfile(id string) error {
	return s.update(func(doc *Document) error {
		delete(doc.PendingBackups, id)
		for i := range doc.Profiles {
			if doc.Profiles[i].ID == id {
				doc.Profiles = append(doc.Profiles[:i], doc.Profiles[i+1:]...)
				break
			}
		}
		return nil
	})
}

func (s *Store) update(fn func(*Document) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	unlock, err := s.acquireFileLock()
	if err != nil { return err }
	defer unlock()

	latest, err := s.readDocument()
	if err != nil { return err }
	next := clone(latest)
	if err := fn(&next); err != nil { return err }
	if err := s.write(next); err != nil { return err }
	s.document = next
	return nil
}

func (s *Store) Reload() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	latest, err := s.readDocument()
	if err != nil { return err }
	s.document = latest
	return nil
}

func (s *Store) readDocument() (Document, error) {
	data, err := os.ReadFile(s.filename)
	if err != nil { return Document{}, fmt.Errorf("read configuration: %w", err) }
	var doc Document
	if err := json.Unmarshal(data, &doc); err != nil { return Document{}, fmt.Errorf("decode configuration %s: %w", s.filename, err) }
	if doc.Servers == nil { doc.Servers = []model.Server{} }
	if doc.Profiles == nil { doc.Profiles = []model.Profile{} }
	if doc.Operations == nil { doc.Operations = []model.OperationLog{} }
	return doc, nil
}

func (s *Store) acquireFileLock() (func(), error) {
	lockPath := s.filename + ".lock"
	deadline := time.Now().Add(10 * time.Second)
	for {
		file, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err == nil {
			_ = file.Close()
			return func() { _ = os.Remove(lockPath) }, nil
		}
		if !os.IsExist(err) { return nil, fmt.Errorf("acquire configuration lock: %w", err) }
		if info, statErr := os.Stat(lockPath); statErr == nil && time.Since(info.ModTime()) > 5*time.Minute {
			_ = os.Remove(lockPath)
			continue
		}
		if time.Now().After(deadline) { return nil, fmt.Errorf("timed out waiting for configuration lock") }
		time.Sleep(50 * time.Millisecond)
	}
}

func (s *Store) write(doc Document) error {
	if err := os.MkdirAll(filepath.Dir(s.filename), 0700); err != nil {
		return fmt.Errorf("create configuration directory: %w", err)
	}

	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("encode configuration: %w", err)
	}

	file, err := os.CreateTemp(filepath.Dir(s.filename), ".config-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary configuration: %w", err)
	}
	tempName := file.Name()
	defer os.Remove(tempName)

	if err := file.Chmod(0600); err != nil {
		file.Close()
		return fmt.Errorf("set configuration permissions: %w", err)
	}
	if _, err := file.Write(data); err != nil {
		file.Close()
		return fmt.Errorf("write configuration: %w", err)
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return fmt.Errorf("sync configuration: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close configuration: %w", err)
	}
	if err := os.Rename(tempName, s.filename); err != nil {
		return fmt.Errorf("replace configuration: %w", err)
	}
	return nil
}

func clone(doc Document) Document {
	data, _ := json.Marshal(doc)
	var result Document
	_ = json.Unmarshal(data, &result)
	return result
}

func (s *Store) AppendOperation(operation model.OperationLog) error {
	return s.update(func(doc *Document) error {
		doc.Operations = append(doc.Operations, operation)
		if len(doc.Operations) > 500 {
			doc.Operations = append([]model.OperationLog{}, doc.Operations[len(doc.Operations)-500:]...)
		}
		return nil
	})
}

func (s *Store) Operations(limit int) []model.OperationLog {
	s.mu.RLock()
	defer s.mu.RUnlock()
	operations := append([]model.OperationLog{}, s.document.Operations...)
	if limit > 0 && len(operations) > limit {
		operations = operations[len(operations)-limit:]
	}
	for left, right := 0, len(operations)-1; left < right; left, right = left+1, right-1 {
		operations[left], operations[right] = operations[right], operations[left]
	}
	return operations
}

func (s *Store) UpdateOperation(id, status, message string, completedAt time.Time, durationMillis int64) error {
	return s.update(func(doc *Document) error {
		for i := range doc.Operations {
			if doc.Operations[i].ID == id {
				doc.Operations[i].Status = status
				doc.Operations[i].Message = message
				doc.Operations[i].CompletedAt = completedAt.UTC()
				doc.Operations[i].DurationMillis = durationMillis
				return nil
			}
		}
		return fmt.Errorf("operation %q not found", id)
	})
}

func (s *Store) SaveBackupCheckpoint(profileID string, checkpoint model.BackupCheckpoint) error {
	return s.update(func(doc *Document) error {
		if doc.PendingBackups == nil { doc.PendingBackups = make(map[string]model.BackupCheckpoint) }
		doc.PendingBackups[profileID] = checkpoint
		return nil
	})
}

func (s *Store) DeleteBackupCheckpoint(profileID string) error {
	return s.update(func(doc *Document) error {
		delete(doc.PendingBackups, profileID)
		return nil
	})
}

 // AcquireOperationLock serializes long repository operations across the GUI and scheduler.
func (s *Store) AcquireOperationLock() (func(), error) {
	return lockOperationFile(s.filename + ".operation.lock")
}
