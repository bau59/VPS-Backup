package appservice

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/bau59/vps-backup/internal/backup"
	"github.com/bau59/vps-backup/internal/model"
	"github.com/bau59/vps-backup/internal/restic"
	"github.com/bau59/vps-backup/internal/sshclient"
)

const backupManifestFilename = "metadata/backup-manifest.json"

func isOpenGoPanelMigrationItem(item model.BackupManifestItem) bool {
	if item.Skipped {
		return false
	}
	switch item.Type {
	case model.BackupItemFiles:
		return item.Kind == "files"
	case model.BackupItemDatabase:
		return item.Kind == "database" || item.Kind == "database-globals"
	case model.BackupItemSystem:
		return item.Kind == "system-applications" ||
			item.Kind == "system-open-go-panel" ||
			item.Kind == "system-open-go-panel-database"
	default:
		return false
	}
}

func restoreItemSelected(item model.BackupManifestItem, selected map[string]struct{}) bool {
	if len(selected) == 0 {
		return true
	}
	if _, ok := selected[item.SnapshotID]; ok {
		return true
	}
	// Keep compatibility with clients that still send profile item IDs.
	_, ok := selected[item.ItemID]
	return ok
}

var (
	restoreCancelMu sync.Mutex
	restoreCancel context.CancelFunc
	restoreProgressMu sync.Mutex
	restoreProgress model.RestoreProgress
)

func (s *AppService) GetBackupRunManifest(profileID, manifestSnapshotID string) (model.BackupManifest, error) {
	profile, err := s.findProfile(profileID)
	if err != nil {
		return model.BackupManifest{}, err
	}
	password, err := s.vault.Get(profile.ID, resticPasswordSecret)
	if err != nil {
		return model.BackupManifest{}, fmt.Errorf("Restic repository password is not available in the system keyring")
	}
	client, err := restic.New(profile.StoragePath, password)
	if err != nil {
		return model.BackupManifest{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return loadBackupRunManifest(ctx, client, profile, manifestSnapshotID)
}

func (s *AppService) RestoreBackupRun(serverID, profileID, manifestSnapshotID string) (model.RestoreRunResult, error) {
	return s.RestoreBackupItems(serverID, profileID, manifestSnapshotID, nil, nil)
}

func (s *AppService) RestoreBackupItems(serverID, profileID, manifestSnapshotID string, itemIDs []string, overrides []model.RestoreOverride) (model.RestoreRunResult, error) {
	started := time.Now().UTC()
	profile, _ := s.findProfile(profileID)
	serverName := ""
	if server, err := s.findServer(serverID); err == nil { serverName = server.Name }
	result, err := s.restoreBackupItems(serverID, profileID, manifestSnapshotID, itemIDs, overrides)
	status, message := "success", "Восстановление завершено"
	if err != nil { status, message = "error", err.Error() }
	restoreProgressMu.Lock()
	bytesTransferred := restoreProgress.Bytes
	if err != nil && strings.Contains(err.Error(), "another backup or restore operation") { bytesTransferred = 0 }
	restoreProgressMu.Unlock()
	s.recordOperation("restore", profile, serverName, status, message, started, bytesTransferred, result)
	return result, err
}

func (s *AppService) restoreBackupItems(serverID, profileID, manifestSnapshotID string, itemIDs []string, overrides []model.RestoreOverride) (model.RestoreRunResult, error) {
	if !backupRunMu.TryLock() { return model.RestoreRunResult{}, fmt.Errorf("another backup or restore operation is already running") }
	defer backupRunMu.Unlock()
	unlockOperation, lockErr := s.store.AcquireOperationLock()
	if lockErr != nil { return model.RestoreRunResult{}, lockErr }
	defer unlockOperation()
	if err := s.store.Reload(); err != nil { return model.RestoreRunResult{}, err }

	ctx, cancel := context.WithCancel(context.Background())
	restoreCancelMu.Lock()
	restoreCancel = cancel
	restoreProgressMu.Lock()
	restoreProgress = model.RestoreProgress{ProfileID: profileID, Stage: "Подключение к целевому серверу"}
	restoreProgressMu.Unlock()
	restoreCancelMu.Unlock()
	defer func() {
		cancel()
		restoreCancelMu.Lock()
		restoreCancel = nil
		restoreCancelMu.Unlock()
	}()

	profile, err := s.findProfile(profileID)
	if err != nil {
		return model.RestoreRunResult{}, err
	}
	server, err := s.findServer(serverID)
	if err != nil {
		return model.RestoreRunResult{}, err
	}
	result := model.RestoreRunResult{
		ManifestSnapshotID: manifestSnapshotID,
		ProfileID:          profile.ID,
		ProfileName:        profile.Name,
		ServerID:           server.ID,
		ServerName:         server.Name,
		StartedAt:          time.Now().UTC(),
		Items:              []model.RestoreItemResult{},
	}

	password, err := s.vault.Get(profile.ID, resticPasswordSecret)
	if err != nil {
		return result, fmt.Errorf("Restic repository password is not available in the system keyring")
	}
	resticClient, err := restic.New(profile.StoragePath, password)
	if err != nil {
		return result, err
	}
	manifest, err := loadBackupRunManifest(ctx, resticClient, profile, manifestSnapshotID)
	if err != nil {
		return result, err
	}

	serverInput := model.ServerInput{
		ID:                 server.ID,
		Name:               server.Name,
		Host:               server.Host,
		Port:               server.Port,
		Username:           server.Username,
		AuthMethod:         server.AuthMethod,
		PrivateKeyPath:     server.PrivateKeyPath,
		HostKeyFingerprint: server.HostKeyFingerprint,
	}
	sshConfig, err := s.sshConfig(serverInput)
	if err != nil {
		return result, err
	}
	remote, _, err := sshclient.Dial(sshConfig)
	if err != nil {
		return result, err
	}
	defer remote.Close()

	serverInfo, err := remote.Inspect()
	if err != nil {
		return result, err
	}
	if serverInfo.UID != "0" {
		return result, fmt.Errorf("restore requires a root SSH connection; connected user UID is %s", serverInfo.UID)
	}

	selected := make(map[string]struct{}, len(itemIDs))
	for _, id := range itemIDs {
		selected[id] = struct{}{}
	}
	overrideBySnapshotID := make(map[string]model.RestoreOverride, len(overrides))
	overrideByItemID := make(map[string]model.RestoreOverride, len(overrides))
	for _, override := range overrides {
		if override.SnapshotID != "" {
			overrideBySnapshotID[override.SnapshotID] = override
		} else {
			overrideByItemID[override.ItemID] = override
		}
	}
	items := make([]model.BackupManifestItem, 0, len(manifest.Items))
	for _, item := range manifest.Items {
		if !restoreItemSelected(item, selected) {
			continue
		}
		if item.Skipped {
			result.SkippedItems = append(result.SkippedItems, item.Name+": "+item.SkipReason)
			continue
		}
		if !isOpenGoPanelMigrationItem(item) {
			result.SkippedItems = append(result.SkippedItems, item.Name+": системный компонент не переносится в режиме миграции Open Go Panel")
			continue
		}
		override, ok := overrideBySnapshotID[item.SnapshotID]
		if !ok {
			override, ok = overrideByItemID[item.ItemID]
		}
		if ok {
			if override.RestorePath != "" && item.Type == model.BackupItemFiles {
				value, err := validateManifestAbsolutePath(override.RestorePath)
				if err != nil {
					return result, fmt.Errorf("invalid restore path for %q: %w", item.Name, err)
				}
				item.RestorePath = value
			}
			if override.RestoreDatabaseName != "" && item.Type == model.BackupItemDatabase && item.Kind == "database" {
				item.RestoreDatabaseName = strings.TrimSpace(override.RestoreDatabaseName)
			}
		}
		items = append(items, item)
	}
	sort.SliceStable(items, func(i, j int) bool {
		return restorePriority(items[i]) < restorePriority(items[j])
	})
	if len(items) == 0 {
		return result, fmt.Errorf("backup run contains no restorable items")
	}
	result.TotalItems = len(items)
	restoreProgressMu.Lock()
	restoreProgress.Total = result.TotalItems
	restoreProgressMu.Unlock()

	for _, item := range items {
 taskStarted:=time.Now()
		restoreProgressMu.Lock()
 bytesBefore:=restoreProgress.Bytes
		restoreProgress.Stage = "Восстановление: " + item.Name
		restoreProgressMu.Unlock()
		command, err := backup.BuildRestoreCommand(item)
		if err != nil {
			return result, fmt.Errorf("prepare restore for %q: %w", item.Name, err)
		}
		err = remote.RunCommandWithInput(ctx, command, func(destination io.Writer) error {
			if item.SourceFormat == "restic-filesystem" {
				sourcePath := item.SourcePath
				if item.Type == model.BackupItemSystem {
					sourcePath = "/"
				}
				return resticClient.DumpArchiveTo(ctx, item.SnapshotID, sourcePath, restoreProgressWriter{destination})
			}
			return resticClient.DumpTo(ctx, item.SnapshotID, item.Filename, restoreProgressWriter{destination})
		})
		if err != nil {
			return result, fmt.Errorf("restore %q failed after %d of %d items: %w",
				item.Name, result.CompletedItems, result.TotalItems, err)
		}
		restoreProgressMu.Lock()
 taskBytes:=restoreProgress.Bytes-bytesBefore
 restoreProgressMu.Unlock()
 target:=item.RestorePath
 if item.RestoreDatabaseName!="" {target=item.RestoreDatabaseName} else if target=="" {target=item.SourcePath}
 result.Items = append(result.Items, model.RestoreItemResult{
 Target:target, Bytes:taskBytes, DurationMillis:time.Since(taskStarted).Milliseconds(),
			ItemID:     item.ItemID,
			Name:       item.Name,
			Kind:       item.Kind,
			SnapshotID: item.SnapshotID,
		})
		result.CompletedItems++
		restoreProgressMu.Lock()
		restoreProgress.Completed = result.CompletedItems
		restoreProgressMu.Unlock()
	}
	result.CompletedAt = time.Now().UTC()
	restoreProgressMu.Lock()
	restoreProgress.Stage = "Готово"
	restoreProgressMu.Unlock()
	return result, nil
}

func (s *AppService) CancelRestore() error {
	restoreCancelMu.Lock()
	cancel := restoreCancel
	restoreCancelMu.Unlock()
	if cancel == nil {
		return fmt.Errorf("no restore is currently running")
	}
	cancel()
	return nil
}

func loadBackupRunManifest(
	ctx context.Context,
	client *restic.Client,
	profile model.Profile,
	manifestSnapshotID string,
) (model.BackupManifest, error) {
	if !validManifestSnapshotID(manifestSnapshotID) {
		return model.BackupManifest{}, fmt.Errorf("invalid backup manifest snapshot ID")
	}
	snapshots, err := client.Snapshots(ctx)
	if err != nil {
		return model.BackupManifest{}, err
	}
	snapshotByID := make(map[string]restic.Snapshot, len(snapshots))
	foundManifest := false
	for _, snapshot := range snapshots {
		snapshotByID[snapshot.ID] = snapshot
		if snapshot.ID == manifestSnapshotID &&
			containsTag(snapshot.Tags, "profile:"+profile.ID) &&
			containsTag(snapshot.Tags, "kind:manifest") {
			foundManifest = true
		}
	}
	if !foundManifest {
		return model.BackupManifest{}, fmt.Errorf("backup manifest snapshot was not found in this profile")
	}

	data, err := client.Dump(ctx, manifestSnapshotID, backupManifestFilename)
	if err != nil {
		return model.BackupManifest{}, fmt.Errorf("read backup run manifest: %w", err)
	}
	var manifest model.BackupManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return model.BackupManifest{}, fmt.Errorf("decode backup run manifest: %w", err)
	}
	if err := validateBackupManifest(profile, manifest); err != nil {
		return model.BackupManifest{}, err
	}
	manifestSnapshot := snapshotByID[manifestSnapshotID]
	if !containsTag(manifestSnapshot.Tags, "server:"+manifest.ServerID) ||
		!containsTag(manifestSnapshot.Tags, "run:"+manifest.RunID) {
		return model.BackupManifest{}, fmt.Errorf("backup manifest tags do not match its contents")
	}
	for _, item := range manifest.Items {
		if item.Skipped {
			continue
		}
		snapshot, ok := snapshotByID[item.SnapshotID]
		if !ok ||
			!containsTag(snapshot.Tags, "profile:"+profile.ID) ||
			!containsTag(snapshot.Tags, "server:"+manifest.ServerID) ||
			!containsTag(snapshot.Tags, "run:"+manifest.RunID) ||
			!containsTag(snapshot.Tags, "item:"+item.ItemID) ||
			!containsTag(snapshot.Tags, "kind:"+item.Kind) {
			return model.BackupManifest{}, fmt.Errorf("manifest item %q does not reference a snapshot from this backup run", item.Name)
		}
	}
	return manifest, nil
}

func validateBackupManifest(profile model.Profile, manifest model.BackupManifest) error {
	if manifest.Version != 1 {
		return fmt.Errorf("unsupported backup manifest version %d", manifest.Version)
	}
	if manifest.ProfileID != profile.ID || strings.TrimSpace(manifest.RunID) == "" || strings.TrimSpace(manifest.ServerID) == "" {
		return fmt.Errorf("backup manifest does not belong to profile %q", profile.Name)
	}
	if len(manifest.Items) == 0 {
		return fmt.Errorf("backup manifest contains no items")
	}

	for index, item := range manifest.Items {
		if item.Skipped {
			if strings.TrimSpace(item.SkipReason) == "" {
				return fmt.Errorf("manifest item %d has no skip reason", index+1)
			}
			continue
		}
		if !validManifestItemID(item.ItemID) || !validManifestSnapshotID(item.SnapshotID) {
			return fmt.Errorf("manifest item %q has an invalid item or snapshot ID", item.Name)
		}
		if !validManifestFilename(item.Filename) {
			return fmt.Errorf("manifest item %q has an invalid Restic filename", item.Name)
		}
		expectedPrefix := path.Join("items", item.ItemID) + "/"
		if !strings.HasPrefix(item.Filename, expectedPrefix) {
			return fmt.Errorf("manifest item %q points outside its own Restic item directory", item.Name)
		}

		switch item.Type {
		case model.BackupItemFiles:
			if item.Kind != "files" || path.Base(item.Filename) != "payload.tar" {
				return fmt.Errorf("manifest item %q has an invalid file stream", item.Name)
			}
			if _, err := validateManifestAbsolutePath(item.SourcePath); err != nil {
				return fmt.Errorf("manifest item %q has an invalid source path: %w", item.Name, err)
			}
			if _, err := validateManifestAbsolutePath(item.RestorePath); err != nil {
				return fmt.Errorf("manifest item %q has an invalid restore path: %w", item.Name, err)
			}
		case model.BackupItemDatabase:
			if item.DatabaseEngine != model.DatabaseEngineMySQL &&
				item.DatabaseEngine != model.DatabaseEngineMariaDB &&
				item.DatabaseEngine != model.DatabaseEnginePostgreSQL {
				return fmt.Errorf("manifest item %q has unsupported database engine %q", item.Name, item.DatabaseEngine)
			}
			if item.Kind != "database" && item.Kind != "database-globals" {
				return fmt.Errorf("manifest item %q has invalid database stream kind", item.Name)
			}
			if item.Kind == "database" && strings.TrimSpace(item.RestoreDatabaseName) == "" {
				return fmt.Errorf("manifest item %q has no restore database name", item.Name)
			}
		case model.BackupItemSystem:
			streams, err := backup.BuildSystemComponentStreams(item.SystemComponent, nil)
			if err != nil {
				return fmt.Errorf("manifest item %q has unsupported system component: %w", item.Name, err)
			}
			matchedStream := false
			for _, stream := range streams {
				if stream.Kind == item.Kind && strings.HasSuffix(item.Filename, "/"+stream.Filename) {
					matchedStream = true
					break
				}
			}
			if !matchedStream {
				return fmt.Errorf("manifest item %q has an invalid system stream kind or filename", item.Name)
			}
		default:
			return fmt.Errorf("manifest item %q has unsupported type %q", item.Name, item.Type)
		}
	}
	return nil
}

func validManifestItemID(value string) bool {
	if value == "" || len(value) > 128 {
		return false
	}
	for _, char := range value {
		if !((char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') ||
			(char >= '0' && char <= '9') || char == '-' || char == '_') {
			return false
		}
	}
	return true
}

func validManifestSnapshotID(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil && strings.ToLower(value) == value
}

func validManifestFilename(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" || path.IsAbs(value) || strings.ContainsAny(value, string([]byte{0, 10, 13})) {
		return false
	}
	for _, segment := range strings.Split(strings.ReplaceAll(value, "\\", "/"), "/") {
		if segment == "" || segment == "." || segment == ".." {
			return false
		}
	}
	return path.Clean(value) != "."
}

func validateManifestAbsolutePath(value string) (string, error) {
	value = path.Clean(strings.TrimSpace(value))
	if !path.IsAbs(value) || strings.ContainsAny(value, string([]byte{0, 10, 13})) {
		return "", fmt.Errorf("path must be absolute")
	}
	return value, nil
}

func restorePriority(item model.BackupManifestItem) int {
	switch {
	case item.Kind == "database-globals":
		return 10
	case item.Type == model.BackupItemDatabase:
		return 20
	case item.Kind == "system-open-go-panel":
		return 25
	case item.Kind == "system-applications", item.Type == model.BackupItemFiles:
		return 30
	case item.Kind == "system-server-files":
		return 40
	case item.Kind == "system-open-go-panel-database":
		return 90
	default:
		return 100
	}
}

type restoreProgressWriter struct { destination io.Writer }
func (w restoreProgressWriter) Write(p []byte) (int, error) {
	n, err := w.destination.Write(p)
	restoreProgressMu.Lock()
	restoreProgress.Bytes += int64(n)
	restoreProgressMu.Unlock()
	return n, err
}

func (s *AppService) GetRestoreProgress(profileID string) model.RestoreProgress {
	restoreProgressMu.Lock()
	defer restoreProgressMu.Unlock()
	if restoreProgress.ProfileID != profileID { return model.RestoreProgress{} }
	return restoreProgress
}
