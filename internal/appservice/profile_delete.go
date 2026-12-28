package appservice

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/bau59/vps-backup/internal/model"
	"github.com/bau59/vps-backup/internal/restic"
	"github.com/bau59/vps-backup/internal/sshclient"
)

// DeleteProfile removes the plan and optionally its exclusively owned local Restic
// repository. Warnings describe cleanup failures after the plan has been removed.
func (s *AppService) DeleteProfile(id, confirmedPath string, deleteBackups bool) ([]string, error) {
	if !backupRunMu.TryLock() {
		return nil, fmt.Errorf("another backup or restore operation is already running")
	}
	defer backupRunMu.Unlock()
	unlock, err := s.store.AcquireOperationLock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	if err := s.store.Reload(); err != nil {
		return nil, err
	}
	profile, err := s.findProfile(id)
	if err != nil {
		return nil, err
	}
	if profile.StoragePath != confirmedPath {
		return nil, fmt.Errorf("storage path changed; reopen the confirmation")
	}

	if deleteBackups {
		if err := s.deleteProfileRepository(profile); err != nil {
			return nil, err
		}
	}
	if err := s.store.DeleteProfile(id); err != nil {
		if deleteBackups {
			return nil, fmt.Errorf("repository was cleared but profile configuration could not be removed: %w", err)
		}
		return nil, err
	}
	warnings := []string{}
	if err := s.clearProfileRemoteCache(profile); err != nil {
		warnings = append(warnings, fmt.Sprintf("Не удалось очистить кэш VPS (~/.cache/vps-backup/restic/%s): %v", id, err))
	}
	if err := s.vault.Delete(id, resticPasswordSecret); err != nil {
		warnings = append(warnings, fmt.Sprintf("Не удалось удалить сохранённый пароль Restic: %v", err))
	}
	return warnings, nil
}

func (s *AppService) deleteProfileRepository(profile model.Profile) error {
	dir, err := validateDeletionPath(profile, s.store.Snapshot().Profiles)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	empty, originalEntries, err := repositoryDeletionEntries(root)
	if err != nil {
		return err
	}
	if empty {
		return nil
	}
	password, err := s.vault.Get(profile.ID, resticPasswordSecret)
	if err != nil {
		return fmt.Errorf("repository password is required before deleting backups: %w", err)
	}
	client, err := restic.New(dir, password)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	snapshots, err := client.Snapshots(ctx)
	if err != nil {
		return fmt.Errorf("verify repository before deletion: %w", err)
	}
	if err := validateSnapshotOwnership(profile.ID, snapshots); err != nil {
		return err
	}
	// Recheck the inventory immediately before mutation. Never recurse into an
	// unvalidated directory: a newly appearing entry must cause removal to fail.
	_, entries, err := repositoryDeletionEntries(root)
	if err != nil {
		return err
	}
	if !slices.Equal(originalEntries, entries) {
		return fmt.Errorf("repository contents changed during verification; nothing removed")
	}
	for _, name := range entries {
		if err := root.Remove(name); err != nil {
			return fmt.Errorf("repository cleanup incomplete; profile retained: %w", err)
		}
	}

	return nil
}

func validateDeletionPath(profile model.Profile, profiles []model.Profile) (string, error) {
	raw := profile.StoragePath
	if !filepath.IsAbs(raw) || filepath.Clean(raw) != raw || strings.ContainsAny(raw, "\x00\r\n") {
		return "", fmt.Errorf("invalid repository path")
	}
	info, err := os.Lstat(raw)
	if err != nil {
		return "", fmt.Errorf("repository directory unavailable: %w", err)
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("repository must be a real directory")
	}
	dir, err := filepath.EvalSymlinks(raw)
	if err != nil {
		return "", err
	}
	// Reject filesystem roots, home directory and system/config paths themselves.
	if filepath.Dir(dir) == dir || filepath.Dir(filepath.Dir(dir)) == filepath.Dir(dir) {
		return "", fmt.Errorf("unsafe repository path")
	}
	for _, get := range []func() (string, error){os.UserHomeDir, os.UserConfigDir} {
		p, err := get()
		if err != nil {
			return "", err
		}
		real, err := filepath.EvalSymlinks(p)
		if err == nil && (strings.EqualFold(real, dir) || pathContains(dir, real)) {
			return "", fmt.Errorf("unsafe repository path")
		}
	}
	for _, other := range profiles {
		if other.ID == profile.ID || strings.TrimSpace(other.StoragePath) == "" {
			continue
		}
		if storagePathsOverlap(raw, other.StoragePath) {
			return "", fmt.Errorf("repository overlaps profile %q", other.Name)
		}
		real, err := filepath.EvalSymlinks(other.StoragePath)
		if err != nil {
			// An offline or unresolved location cannot be proven independent.
			return "", fmt.Errorf("cannot verify repository path of profile %q: %w", other.Name, err)
		}
		if pathContains(dir, real) || pathContains(real, dir) {
			return "", fmt.Errorf("repository overlaps profile %q", other.Name)
		}
		otherInfo, err := os.Stat(real)
		if err != nil {
			return "", err
		}
		if os.SameFile(info, otherInfo) {
			return "", fmt.Errorf("repository is shared with profile %q", other.Name)
		}
	}
	return dir, nil
}

func pathContains(parent, child string) bool {
	// Conservatively reject case aliases on case-insensitive macOS/Windows volumes.
	rel, err := filepath.Rel(strings.ToLower(parent), strings.ToLower(child))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

func validateSnapshotOwnership(id string, snapshots []restic.Snapshot) error {
	for _, snapshot := range snapshots {
		if !containsTag(snapshot.Tags, "profile:"+id) {
			return fmt.Errorf("repository contains snapshots not owned by this profile")
		}
		for _, tag := range snapshot.Tags {
			if strings.HasPrefix(tag, "profile:") && tag != "profile:"+id {
				return fmt.Errorf("repository contains shared snapshots")
			}
		}
	}
	return nil
}

func hexName(name string, size int) bool {
	if len(name) != size {
		return false
	}
	for _, c := range name {
		if !strings.ContainsRune("0123456789abcdef", c) {
			return false
		}
	}
	return true
}

func validateRepositoryLayout(root *os.Root) (bool, error) {
	empty, _, err := repositoryDeletionEntries(root)
	return empty, err
}

// Return validated entries in removal order (children before parents, config last).
func repositoryDeletionEntries(root *os.Root) (bool, []string, error) {
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return false, nil, err
	}
	if len(entries) == 0 {
		return true, nil, nil
	}
	var removal []string
	configFound := false
	for _, entry := range entries {
		name := entry.Name()
		if name == "config" {
			info, err := entry.Info()
			if err != nil {
				return false, nil, err
			}
			if !info.Mode().IsRegular() {
				return false, nil, fmt.Errorf("invalid Restic config file")
			}
			configFound = true
			continue
		}
		switch name {
		case "data", "index", "snapshots", "keys", "locks":
		default:
			return false, nil, fmt.Errorf("repository contains unrelated entry %q; nothing removed", name)
		}
		if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			return false, nil, fmt.Errorf("invalid Restic directory %q", name)
		}
		children, err := fs.ReadDir(root.FS(), name)
		if err != nil {
			return false, nil, err
		}
		if name == "locks" && len(children) > 0 {
			return false, nil, fmt.Errorf("repository contains Restic locks; close all operations before deletion")
		}
		for _, child := range children {
			childPath := path.Join(name, child.Name())
			if name == "data" {
				if !child.IsDir() || !hexName(child.Name(), 2) {
					return false, nil, fmt.Errorf("unexpected Restic data entry")
				}
				packs, err := fs.ReadDir(root.FS(), childPath)
				if err != nil {
					return false, nil, err
				}
				for _, pack := range packs {
					info, err := pack.Info()
					if err != nil {
						return false, nil, err
					}
					if !info.Mode().IsRegular() || !hexName(pack.Name(), 64) || !strings.HasPrefix(pack.Name(), child.Name()) {
						return false, nil, fmt.Errorf("unexpected Restic pack entry")
					}
					removal = append(removal, path.Join(childPath, pack.Name()))
				}
			} else {
				info, err := child.Info()
				if err != nil {
					return false, nil, err
				}
				if !info.Mode().IsRegular() || !hexName(child.Name(), 64) {
					return false, nil, fmt.Errorf("unexpected Restic %s entry", name)
				}
			}
			removal = append(removal, childPath)
		}
		removal = append(removal, name)
	}
	if !configFound {
		return false, nil, fmt.Errorf("directory is not a Restic repository; nothing removed")
	}
	return false, append(removal, "config"), nil
}

func remoteCacheCleanupCommand(home, id string) (string, error) {
	if !validManifestItemID(id) || !path.IsAbs(home) || path.Clean(home) != home || home == "/" || strings.ContainsAny(home, "\x00\r\n") {
		return "", fmt.Errorf("invalid VPS cache path")
	}
	// Resolve each managed component without following symlinks. Never remove the
	// shared credentials directory or the installed Restic executable.
	return "cd -- " + quoteRemoteShell(home) + " || exit 1; " +
		"for part in .cache vps-backup restic; do " +
		"if [ -L \"$part\" ]; then exit 1; fi; " +
		"if [ ! -e \"$part\" ]; then exit 0; fi; " +
		"cd -- \"$part\" || exit 1; done; " +
		"target=" + quoteRemoteShell(id) + "; " +
		"if [ -L \"$target\" ]; then exit 1; fi; " +
		"if [ ! -e \"$target\" ]; then exit 0; fi; " +
		"[ -d \"$target\" ] || exit 1; " +
		"command -v mountpoint >/dev/null 2>&1 || exit 1; " +
		"if mountpoint -q -- \"$target\"; then exit 1; fi; " +
		"rm -rf --one-file-system -- \"$target\" && [ ! -e \"$target\" ]", nil
}

func (s *AppService) clearProfileRemoteCache(profile model.Profile) error {
	server, err := s.findServer(profile.ServerID)
	if err != nil {
		return err
	}
	cfg, err := s.sshConfig(model.ServerInput{ID: server.ID, Host: server.Host, Port: server.Port, Username: server.Username, AuthMethod: server.AuthMethod, PrivateKeyPath: server.PrivateKeyPath, HostKeyFingerprint: server.HostKeyFingerprint})
	if err != nil {
		return err
	}
	remote, _, err := sshclient.Dial(cfg)
	if err != nil {
		return err
	}
	defer remote.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	home, err := remote.RunCommand(ctx, "printf '%s\\n' \"$HOME\"")
	if err != nil {
		return err
	}
	command, err := remoteCacheCleanupCommand(strings.TrimSpace(home), profile.ID)
	if err != nil {
		return err
	}
	_, err = remote.RunCommand(ctx, command)
	return err
}
