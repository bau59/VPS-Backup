package appservice

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/bau59/vps-backup/internal/backup"
	"github.com/bau59/vps-backup/internal/model"
	"github.com/bau59/vps-backup/internal/restic"
	"github.com/bau59/vps-backup/internal/restserver"
	"github.com/bau59/vps-backup/internal/sshclient"
	"github.com/google/uuid"
)

const resticPasswordSecret = "restic-password"

var (
	backupRunMu sync.Mutex
	backupCancelMu sync.Mutex
	backupCancel context.CancelFunc
	progressMu sync.Mutex
	backupProgress model.BackupProgress
)

type backupTask struct {
	item                model.BackupItem
	kind                string
	filename            string
	command             string
	sourcePath          string
	sourcePaths         []string
	excludePatterns     []string
	sourceIsDir         bool
	remoteFilesystem    bool
	expandGlobs         bool
	requiresRoot        bool
	skipped             bool
	skipReason          string
	databaseName        string
	restoreDatabaseName string
	engine              string
}

type resolvedDatabase struct {
	name   string
	engine string
}

type backupConnectionError struct {
	err            error
	retryAttempted bool
}

func (e *backupConnectionError) Error() string {
	if e.retryAttempted {
		return fmt.Sprintf("SSH reconnect attempt failed: %v", e.err)
	}
	return fmt.Sprintf("SSH connection failed: %v", e.err)
}

func (e *backupConnectionError) Unwrap() error {
	return e.err
}

func (s *AppService) GetProfileRepositoryStatus(profileID string) (model.ProfileRepositoryStatus, error) {
	profile, err := s.findProfile(profileID)
	if err != nil {
		return model.ProfileRepositoryStatus{}, err
	}
	status := model.ProfileRepositoryStatus{
		ProfileID:      profile.ID,
		RepositoryPath: profile.StoragePath,
	}

	binary, err := restic.BinaryPath()
	if err != nil {
		return status, err
	}
	client, err := restic.NewWithBinary(binary, profile.StoragePath, "status-check")
	if err != nil {
		return status, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	status.ResticVersion, err = client.Version(ctx)
	if err != nil {
		return status, err
	}
	status.Initialized = client.RepositoryExists()
	if !status.Initialized {
		return status, nil
	}

	password, err := s.vault.Get(profile.ID, resticPasswordSecret)
	if err != nil {
		return status, nil
	}
	status.PasswordStored = true

	client, err = restic.NewWithBinary(binary, profile.StoragePath, password)
	if err != nil {
		return status, err
	}
	snapshots, err := client.Snapshots(ctx)
	if err != nil {
		status.Message = err.Error()
		if strings.Contains(strings.ToLower(err.Error()), "already locked") || strings.Contains(strings.ToLower(err.Error()), "repository is locked") {
			status.Busy = true
			status.Message = "Restic-репозиторий занят другой операцией. Повторите позже."
		}
		return status, nil
	}
	status.Unlocked = true
	status.SnapshotCount = len(snapshots)
	return status, nil
}

func (s *AppService) InitializeProfileRepository(profileID, password string) (model.ProfileRepositoryStatus, error) {
	if !backupRunMu.TryLock() {
		return model.ProfileRepositoryStatus{}, fmt.Errorf("another backup or restore operation is already running")
	}
	defer backupRunMu.Unlock()
	unlock, err := s.store.AcquireOperationLock()
	if err != nil {
		return model.ProfileRepositoryStatus{}, err
	}
	defer unlock()
	if err := s.store.Reload(); err != nil {
		return model.ProfileRepositoryStatus{}, err
	}

	profile, err := s.findProfile(profileID)
	if err != nil {
		return model.ProfileRepositoryStatus{}, err
	}
	if strings.TrimSpace(password) == "" {
		return model.ProfileRepositoryStatus{}, fmt.Errorf("Restic password must contain at least 12 characters")
	}

	binary, err := restic.BinaryPath()
	if err != nil {
		return model.ProfileRepositoryStatus{}, err
	}
	client, err := restic.NewWithBinary(binary, profile.StoragePath, password)
	if err != nil {
		return model.ProfileRepositoryStatus{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	if client.RepositoryExists() {
		if _, err := client.Snapshots(ctx); err != nil {
			return model.ProfileRepositoryStatus{}, fmt.Errorf("cannot unlock existing Restic repository: %w", err)
		}
		if err := s.vault.Set(profile.ID, resticPasswordSecret, password); err != nil {
			return model.ProfileRepositoryStatus{}, err
		}
		return s.GetProfileRepositoryStatus(profile.ID)
	}

	if len(password) < 12 {
		return model.ProfileRepositoryStatus{}, fmt.Errorf("new Restic password must contain at least 12 characters")
	}
	previousPassword, previousPasswordErr := s.vault.Get(profile.ID, resticPasswordSecret)
	hasPreviousPassword := previousPasswordErr == nil
	if err := s.vault.Set(profile.ID, resticPasswordSecret, password); err != nil {
		return model.ProfileRepositoryStatus{}, err
	}
	if err := client.Init(ctx); err != nil {
		if hasPreviousPassword {
			_ = s.vault.Set(profile.ID, resticPasswordSecret, previousPassword)
		} else {
			_ = s.vault.Delete(profile.ID, resticPasswordSecret)
		}
		return model.ProfileRepositoryStatus{}, err
	}
	return s.GetProfileRepositoryStatus(profile.ID)
}

func (s *AppService) GetProfileBackupHistory(profileID string) ([]model.BackupSnapshot, error) {
	profile, err := s.findProfile(profileID)
	if err != nil {
		return nil, err
	}
	password, err := s.vault.Get(profile.ID, resticPasswordSecret)
	if err != nil {
		return nil, fmt.Errorf("Restic repository is locked; enter its password first")
	}
	client, err := restic.New(profile.StoragePath, password)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	snapshots, err := client.Snapshots(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]model.BackupSnapshot, 0)
	profileTag := "profile:" + profile.ID
	for _, snapshot := range snapshots {
		if !containsTag(snapshot.Tags, profileTag) || !containsTag(snapshot.Tags, "kind:manifest") {
			continue
		}
		serverName := ""
		serverID := tagValue(snapshot.Tags, "server:")
		for _, server := range s.store.Snapshot().Servers {
			if server.ID == serverID {
				serverName = server.Name
				break
			}
		}
		result = append(result, model.BackupSnapshot{
			ID:         snapshot.ID,
			ShortID:    snapshot.ShortID,
			Time:       snapshot.Time,
			Hostname:   snapshot.Hostname,
			ServerName: serverName,
			Username:   snapshot.Username,
			Tags:       snapshot.Tags,
			Paths:      snapshot.Paths,
		})
	}
	return result, nil
}

func (s *AppService) RunBackup(serverID, profileID string) (model.BackupRunResult, error) {
	return s.runBackupRecorded(serverID, profileID, false)
}

func (s *AppService) RestartBackup(serverID, profileID string) (model.BackupRunResult, error) {
	return s.runBackupRecorded(serverID, profileID, true)
}

func (s *AppService) GetBackupCheckpoint(profileID string) (model.BackupCheckpoint, error) {
	if err := s.store.Reload(); err != nil { return model.BackupCheckpoint{}, err }
	return s.store.Snapshot().PendingBackups[profileID], nil
}

func (s *AppService) runBackupRecorded(serverID, profileID string, fresh bool) (model.BackupRunResult, error) {
	started := time.Now().UTC()
	profile, _ := s.findProfile(profileID)
	serverName := ""
	if server, err := s.findServer(serverID); err == nil { serverName = server.Name }
	result, err := s.runBackup(serverID, profileID, fresh)
	status, message := "success", "Резервирование завершено"
	if err != nil { status, message = "error", err.Error() }
	progressMu.Lock()
	bytesTransferred := backupProgress.Bytes
	if err != nil && strings.Contains(err.Error(), "another backup or restore operation") {
		bytesTransferred = 0
	}
	if err != nil && backupProgress.ProfileID == profileID &&
		!strings.Contains(err.Error(), "another backup or restore operation") {
		backupProgress.Stage = "Ошибка"
	}
	progressMu.Unlock()
	s.recordOperation("backup", profile, serverName, status, message, started, bytesTransferred, result)
	return result, err
}

func (s *AppService) runBackup(serverID, profileID string, fresh bool) (model.BackupRunResult, error) {
	if !backupRunMu.TryLock() { return model.BackupRunResult{}, fmt.Errorf("another backup or restore operation is already running") }
	defer backupRunMu.Unlock()
	unlockOperation, lockErr := s.store.AcquireOperationLock()
	if lockErr != nil { return model.BackupRunResult{}, lockErr }
	defer unlockOperation()
	if err := s.store.Reload(); err != nil { return model.BackupRunResult{}, err }

	ctx, cancel := context.WithCancel(context.Background())
	backupCancelMu.Lock()
	backupCancel = cancel
	progressMu.Lock()
	backupProgress = model.BackupProgress{ProfileID: profileID, Stage: "Подключение к серверу"}
	progressMu.Unlock()
	backupCancelMu.Unlock()
	defer func() {
		cancel()
		backupCancelMu.Lock()
		backupCancel = nil
		backupCancelMu.Unlock()
	}()

	profile, err := s.findProfile(profileID)
	if err != nil {
		return model.BackupRunResult{}, err
	}
	if profile.ServerID == "" || profile.ServerID != serverID {
		return model.BackupRunResult{}, fmt.Errorf("select and save the profile source server before backup")
	}
	server, err := s.findServer(profile.ServerID)
	if err != nil {
		return model.BackupRunResult{}, err
	}
	result := model.BackupRunResult{
		RunID:       uuid.NewString(),
		ProfileID:   profile.ID,
		ProfileName: profile.Name,
		ServerID:    server.ID,
		ServerName:  server.Name,
		StartedAt:   time.Now().UTC(),
		Items:       []model.BackupItemResult{},
	}

	password, err := s.vault.Get(profile.ID, resticPasswordSecret)
	if err != nil {
		return result, fmt.Errorf("Restic repository password is not available in the system keyring")
	}
	resticClient, err := restic.New(profile.StoragePath, password)
	if err != nil {
		return result, err
	}
	if !resticClient.RepositoryExists() {
		return result, fmt.Errorf("Restic repository is not initialized for profile %q", profile.Name)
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

	tasks, err := prepareBackupTasks(ctx, remote, profile)
	if err != nil {
		return result, err
	}
	serverInfo, err := remote.Inspect()
	if err != nil {
		return result, fmt.Errorf("inspect source server before backup: %w", err)
	}
	remoteHome := ""
	remoteResticPath := ""
	needsRemoteRestic := false
	for _, task := range tasks {
		if !task.skipped && task.remoteFilesystem {
			needsRemoteRestic = true
			break
		}
	}
	if needsRemoteRestic {
		remoteHome, err = remote.RunCommand(ctx, "printf '%s\\n' \"$HOME\"")
		if err != nil {
			return result, fmt.Errorf("resolve source server home directory: %w", err)
		}
		remoteHome = strings.TrimSpace(remoteHome)
		remoteResticPath, err = serverResticPath(remoteHome, serverInfo.Arch)
		if err != nil {
			return result, err
		}
		versionOutput, versionErr := remote.RunCommand(ctx, quoteRemoteShell(remoteResticPath)+" version")
		if versionErr != nil || !strings.Contains(versionOutput, "restic "+restic.BundledVersion()) {
			return result, fmt.Errorf("Restic %s is not installed for VPS Backup on the source server; open the server connection and install it before running this profile", restic.BundledVersion())
		}
	}
	if len(tasks) == 0 {
		return result, fmt.Errorf("profile %q has no executable backup items", profile.Name)
	}
	manifest := model.BackupManifest{
		Version:         1,
		RunID:           result.RunID,
		ProfileID:       profile.ID,
		ProfileName:     profile.Name,
		ServerID:        server.ID,
		ServerName:      server.Name,
		StartedAt:       result.StartedAt,
		ExcludePatterns: append([]string{}, profile.ExcludePatterns...),
		Items:           []model.BackupManifestItem{},
	}
	executableTasks := make([]backupTask, 0, len(tasks))
	for _, task := range tasks {
		if !task.skipped {
			executableTasks = append(executableTasks, task)
			continue
		}
		result.SkippedItems = append(result.SkippedItems, task.item.Name+": "+task.skipReason)
		manifest.Items = append(manifest.Items, model.BackupManifestItem{
			ItemID:          task.item.ID,
			Name:            backupTaskDisplayName(task),
			Type:            task.item.Type,
			Kind:            task.kind,
			SourcePath:      task.sourcePath,
			SystemComponent: task.item.SystemComponent,
			Skipped:         true,
			SkipReason:      task.skipReason,
		})
	}
	if len(executableTasks) == 0 {
		return result, fmt.Errorf("profile %q has no installed or executable backup items", profile.Name)
	}
	// Validate account export before streaming large database dumps.
	for _, task := range executableTasks {
		if task.kind == "database-globals" && task.engine != model.DatabaseEnginePostgreSQL {
			if _, err := remote.RunCommand(ctx, "{\n"+task.command+"\n} >/dev/null"); err != nil {
				return result, fmt.Errorf("MySQL account export preflight: %w", err)
			}
		}
	}
	// Discovery and preflight are complete; data tasks use separate SSH sessions.
	_ = remote.Close()

	var restServer *restserver.Server
	if needsRemoteRestic {
		restServer, err = restserver.Start(ctx, profile.StoragePath)
		if err != nil {
			return result, fmt.Errorf("start local Restic REST backend: %w", err)
		}
		defer func() {
			if restServer != nil {
				restServer.Close()
			}
		}()
	}
	restServerAddress := ""
	if restServer != nil {
		restServerAddress = restServer.Address()
	}

	// Only reuse snapshots from an identical source, destination and task plan.
	fingerprintData, err := json.Marshal([]any{profile.ID, profile.ServerID, profile.StoragePath, profile.Items, profile.ExcludePatterns, server.Host, server.Port, server.Username, server.HostKeyFingerprint})
	if err != nil { return result, err }
	hash := sha256.New()
	_, _ = hash.Write(fingerprintData)
	for _, task := range executableTasks {
		data, err := json.Marshal([]any{task.filename, task.command, task.kind, task.sourcePath, task.sourcePaths, task.excludePatterns, task.remoteFilesystem, task.expandGlobs, task.requiresRoot, task.sourceIsDir, task.databaseName, task.restoreDatabaseName, task.engine})
		if err != nil { return result, err }
		_, _ = hash.Write(data)
	}
	fingerprint := fmt.Sprintf("%x", hash.Sum(nil))
	checkpoint := model.BackupCheckpoint{Fingerprint: fingerprint, RunID: result.RunID, StartedAt: result.StartedAt, Snapshots: map[string]string{}}
	available := map[string]restic.Snapshot{}
	allSnapshots, err := resticClient.Snapshots(ctx)
	if err != nil {
		return result, err
	}
	parentSnapshots := make(map[string]restic.Snapshot)
	for _, task := range executableTasks {
		if !task.remoteFilesystem {
			continue
		}
		if parent, ok := latestTaskParentSnapshot(allSnapshots, profile.ID, server.ID, task); ok {
			parentSnapshots[task.filename] = parent
		}
	}
	if pending, ok := s.store.Snapshot().PendingBackups[profile.ID]; ok && !fresh {
		if pending.Fingerprint != fingerprint {
			return result, fmt.Errorf("backup plan changed; start a new backup explicitly")
		}
		for _, snapshot := range allSnapshots {
			if containsTag(snapshot.Tags, "profile:"+profile.ID) && containsTag(snapshot.Tags, "server:"+server.ID) && containsTag(snapshot.Tags, "run:"+pending.RunID) {
				if containsTag(snapshot.Tags, "kind:manifest") {
					// The prior process may have exited after committing the manifest.
					fresh = true
				}
				available[snapshot.ID] = snapshot
			}
		}
		if !fresh {
			checkpoint = pending
			if checkpoint.Snapshots == nil { checkpoint.Snapshots = map[string]string{} }
			result.RunID, result.StartedAt = pending.RunID, pending.StartedAt
			manifest.RunID, manifest.StartedAt = pending.RunID, pending.StartedAt
		}
	}
	if err := s.store.SaveBackupCheckpoint(profile.ID, checkpoint); err != nil { return result, err }
	result.TotalItems = len(executableTasks)
	progressMu.Lock()
	backupProgress.Total = result.TotalItems
	progressMu.Unlock()

	var taskErrors []string
	for taskIndex, task := range executableTasks {
 taskStarted := time.Now()
		if ctx.Err() != nil { return result, ctx.Err() }
		progressMu.Lock()
		backupProgress.CurrentTask = taskIndex + 1
		backupProgress.Stage = "Передача данных"
		backupProgress.ProcessedBytes = 0
		backupProgress.TotalBytes = 0
		if task.remoteFilesystem {
			backupProgress.Stage = "Сканирование и инкрементальная передача"
		}
		backupProgress.CurrentItem = backupTaskProgressName(task)
		progressMu.Unlock()
		tags := []string{
			"profile:" + profile.ID,
			"server:" + server.ID,
			"run:" + result.RunID,
			"item:" + task.item.ID,
			"kind:" + task.kind,
		}
		if task.databaseName != "" {
			encodedName := base64.RawURLEncoding.EncodeToString([]byte(task.databaseName))
			tags = append(tags, "database:"+encodedName, "engine:"+task.engine)
		}

		snapshotHost := server.Name + "-" + shortServerID(server.ID)
		snapshot, reuse := available[checkpoint.Snapshots[task.filename]]
		reuse = reuse && containsTag(snapshot.Tags, "item:"+task.item.ID) && containsTag(snapshot.Tags, "kind:"+task.kind)
		if reuse && !task.remoteFilesystem {
			matches := false
			for _, name := range snapshot.Paths { if strings.TrimPrefix(name, "/") == task.filename { matches = true } }
			reuse = matches
		}
		var err error
		if !reuse {
			if task.remoteFilesystem {
				parentID := parentSnapshots[task.filename].ID
				snapshot, err = backupRemoteFilesystemTask(ctx, resticClient, sshConfig, restServerAddress, remoteHome, remoteResticPath, profile.ID, password, snapshotHost, tags, parentID, task)
			} else {
				snapshot, err = backupTaskStream(ctx, resticClient, sshConfig, task.filename, snapshotHost, tags, task.command)
			}
		}
		if err != nil {
			if ctx.Err() != nil { return result, ctx.Err() }
			var connectionErr *backupConnectionError
			if errors.As(err, &connectionErr) {
				return result, fmt.Errorf("%s: %w; remaining backup tasks were stopped", backupTaskProgressName(task), err)
			}
			taskErrors = append(taskErrors, fmt.Sprintf("%s: %v", backupTaskProgressName(task), err))
			continue
		}

		checkpoint.Snapshots[task.filename] = snapshot.ID
		if err := s.store.SaveBackupCheckpoint(profile.ID, checkpoint); err != nil { return result, err }
		var metrics *model.BackupMetrics
 if snapshot.Summary != nil { metrics=&model.BackupMetrics{ProcessedBytes:snapshot.Summary.TotalBytes, Files:snapshot.Summary.TotalFiles, AddedBytes:snapshot.Summary.AddedBytes, PackedBytes:snapshot.Summary.PackedBytes} }
 itemResult := model.BackupItemResult{
 Kind:task.kind, SourcePath:task.sourcePath, Metrics:metrics, DurationMillis:time.Since(taskStarted).Milliseconds(), Reused:reuse,
			ItemID:          task.item.ID,
			Name:            backupTaskDisplayName(task),
			Type:            task.item.Type,
			SystemComponent: task.item.SystemComponent,
			SnapshotID:      snapshot.ID,
		}
		if task.databaseName != "" {
			itemResult.DatabaseName = task.databaseName
			itemResult.Engine = task.engine
		}
		result.Items = append(result.Items, itemResult)
		result.CompletedItems++
		progressMu.Lock()
		backupProgress.Completed = result.CompletedItems
		backupProgress.CurrentItem = ""
		progressMu.Unlock()
		manifest.Items = append(manifest.Items, model.BackupManifestItem{
			ItemID:              task.item.ID,
			Name:                backupTaskDisplayName(task),
 Metrics:metrics, DurationMillis:itemResult.DurationMillis,
			Type:                task.item.Type,
			Kind:                task.kind,
			SourcePath:          firstNonEmpty(task.sourcePath, task.item.SourcePath),
			RestorePath:         task.item.RestorePath,
			Filename:            task.filename,
			SourceIsDir:         task.sourceIsDir,
			SourceFormat:        sourceFormatForTask(task),
			SystemComponent:     task.item.SystemComponent,
			DatabaseEngine:      task.engine,
			DatabaseName:        task.databaseName,
			RestoreDatabaseName: task.restoreDatabaseName,
			SnapshotID:          snapshot.ID,
		})
	}
	if len(taskErrors) > 0 {
		return result, fmt.Errorf("partial backup: %d of %d tasks saved; %s", result.CompletedItems, result.TotalItems, strings.Join(taskErrors, "; "))
	}
	if restServer != nil {
		restServer.Close()
		restServer = nil
	}
	result.CompletedAt = time.Now().UTC()
	manifest.CompletedAt = result.CompletedAt
	manifestData, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return result, fmt.Errorf("encode backup manifest: %w", err)
	}
	progressMu.Lock()
	backupProgress.Stage = "Сохранение манифеста"
	backupProgress.CurrentItem = ""
	progressMu.Unlock()
	manifestSnapshot, err := resticClient.BackupStream(
		ctx,
		"metadata/backup-manifest.json",
		server.Name + "-" + shortServerID(server.ID),
		[]string{
			"profile:" + profile.ID,
			"server:" + server.ID,
			"run:" + result.RunID,
			"kind:manifest",
		},
		func(destination io.Writer) error {
			_, err := destination.Write(manifestData)
			return err
		},
	)
	if err != nil {
		return result, fmt.Errorf("backup data streams completed, but run manifest was not saved: %w", err)
	}
	result.ManifestSnapshotID = manifestSnapshot.ID
	if err := s.store.DeleteBackupCheckpoint(profile.ID); err != nil { return result, fmt.Errorf("backup saved but checkpoint cleanup failed: %w", err) }
	if profile.Retention.Enabled {
		retentionStarted := time.Now().UTC()
		retentionArgs, retentionErr := retentionArgs(profile.Retention)
		if retentionErr == nil {
			retentionCtx, retentionCancel := context.WithTimeout(ctx, 2*time.Hour)
			progressMu.Lock()
			backupProgress.Stage = "Применение политики хранения (ожидание блокировки до 30 мин.)"
			progressMu.Unlock()
			_, retentionErr = resticClient.Forget(retentionCtx, retentionArgs...)
			if retentionErr == nil {
				progressMu.Lock()
				backupProgress.Stage = "Очистка неиспользуемых данных (ожидание блокировки до 30 мин.)"
				progressMu.Unlock()
				retentionErr = resticClient.Prune(retentionCtx)
			}
			retentionCancel()
		}
		if retentionErr != nil {
			result.RetentionWarning = "Резервная копия сохранена, но очистка старых снимков не выполнена: " + retentionErr.Error()
			s.recordOperation("retention", profile, server.Name, "error", result.RetentionWarning, retentionStarted, 0)
		} else {
			s.recordOperation("retention", profile, server.Name, "success", "Политика хранения применена после успешного резервирования.", retentionStarted, 0)
		}
	}
	progressMu.Lock()
	backupProgress.Completed = backupProgress.Total
	backupProgress.Stage = "Готово"
	progressMu.Unlock()
	return result, nil
}

func (s *AppService) CancelBackup() {
	backupCancelMu.Lock()
	cancel := backupCancel
	backupCancelMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func prepareBackupTasks(ctx context.Context, remote *sshclient.Client, profile model.Profile) ([]backupTask, error) {
	tasks := make([]backupTask, 0)
	postgresGlobalsAdded := false
	mysqlGlobalsAdded := false
	for _, item := range profile.Items {
		switch item.Type {
		case model.BackupItemFiles:
			sourceTypeCommand, err := backup.BuildSourceTypeCommand(item.SourcePath)
			if err != nil {
				return nil, fmt.Errorf("inspect file item %q: %w", item.Name, err)
			}
			sourceType, err := remote.RunCommand(ctx, sourceTypeCommand)
			if err != nil {
				return nil, fmt.Errorf("inspect source path for item %q: %w", item.Name, err)
			}
			tasks = append(tasks, backupTask{
				item:             item,
				kind:             "files",
				filename:         path.Join("items", item.ID, "payload.tar"),
				sourcePath:       item.SourcePath,
				sourcePaths:      []string{item.SourcePath},
				excludePatterns:  append([]string{}, profile.ExcludePatterns...),
				remoteFilesystem: true,
				sourceIsDir:      strings.TrimSpace(sourceType) == "directory",
			})

		case model.BackupItemSystem:
			streams, err := backup.BuildSystemComponentStreams(item.SystemComponent, profile.ExcludePatterns)
			if err != nil {
				return nil, fmt.Errorf("prepare server component %q: %w", item.Name, err)
			}
			componentPresent := true
			if len(streams) > 0 && streams[0].Optional && remote != nil {
				presence, err := remote.RunCommand(ctx, streams[0].PresenceCommand)
				if err != nil {
					return nil, fmt.Errorf("check server component %q: %w", item.Name, err)
				}
				componentPresent = strings.TrimSpace(presence) == "present"
			}
			if !componentPresent && profile.Preset != model.ProfilePresetFullVPS {
				return nil, fmt.Errorf("server component %q is required by this profile but is not installed", item.Name)
			}
			for _, stream := range streams {
				task := backupTask{
					item:             item,
					kind:             stream.Kind,
					filename:         path.Join("items", item.ID, stream.Filename),
					command:          stream.Command,
					sourcePath:       stream.SourcePath,
					sourcePaths:      append([]string{}, stream.SourcePaths...),
					excludePatterns:  append([]string{}, stream.ExcludePatterns...),
					remoteFilesystem: len(stream.SourcePaths) > 0,
					expandGlobs:      len(stream.SourcePaths) > 1 || (len(stream.SourcePaths) == 1 && strings.ContainsAny(stream.SourcePaths[0], "*?[")),
					requiresRoot:     stream.RequiresRoot,
				}
				if !componentPresent {
					task.skipped = true
					task.skipReason = "Open Go Panel is not installed on the source server"
				}
				tasks = append(tasks, task)
			}

		case model.BackupItemDatabase:
			databases, err := resolveDatabases(ctx, remote, item)
			if err != nil {
				return nil, fmt.Errorf("discover databases for item %q: %w", item.Name, err)
			}
			hasPostgreSQL := false
			hasMySQL := false
			mysqlEngine := ""
			for _, database := range databases {
				command, err := backup.BuildDatabaseDumpCommand(database.engine, database.name)
				if err != nil {
					return nil, err
				}
				extension := ".sql"
				if database.engine == model.DatabaseEnginePostgreSQL {
					extension = ".dump"
					hasPostgreSQL = true
				}
				if database.engine == model.DatabaseEngineMySQL || database.engine == model.DatabaseEngineMariaDB {
					hasMySQL = true
					mysqlEngine = database.engine
				}
				encodedName := base64.RawURLEncoding.EncodeToString([]byte(database.name))
				restoreDatabaseName := database.name
				if item.RestoreDatabaseName != "" && item.RestoreDatabaseName != "*" {
					restoreDatabaseName = item.RestoreDatabaseName
				}
				tasks = append(tasks, backupTask{
					item:                item,
					kind:                "database",
					filename:            path.Join("items", item.ID, "database-"+encodedName+extension),
					command:             command,
					databaseName:        database.name,
					restoreDatabaseName: restoreDatabaseName,
					engine:              database.engine,
				})
			}
			if hasPostgreSQL && !postgresGlobalsAdded {
				postgresGlobalsAdded = true
				tasks = append(tasks, backupTask{
					item:                item,
					kind:                "database-globals",
					filename:            path.Join("items", item.ID, "postgres-globals.sql"),
					command:             backup.BuildPostgreSQLGlobalsCommand(),
					engine: model.DatabaseEnginePostgreSQL,
				})
			}
			if hasMySQL && !mysqlGlobalsAdded {
				mysqlGlobalsAdded = true
				tasks = append(tasks, backupTask{
					item:                item,
					kind:                "database-globals",
					filename:            path.Join("items", item.ID, "mysql-global-users.sql"),
					command:             backup.BuildMySQLGlobalsCommand(),
					engine: mysqlEngine,
				})
			}
		default:
			return nil, fmt.Errorf("unsupported backup item type %q", item.Type)
		}
	}
	return tasks, nil
}

func resolveDatabases(ctx context.Context, remote *sshclient.Client, item model.BackupItem) ([]resolvedDatabase, error) {
	engines := []string{item.DatabaseEngine}
	if item.DatabaseEngine == model.DatabaseEngineAuto {
		engines = []string{model.DatabaseEngineMySQL, model.DatabaseEnginePostgreSQL}
	}

	result := make([]resolvedDatabase, 0)
	for _, engine := range engines {
		command, err := backup.BuildDatabaseListCommand(engine)
		if err != nil {
			return nil, err
		}
		output, err := remote.RunCommand(ctx, command)
		if err != nil {
			return nil, fmt.Errorf("%s database discovery: %w", engine, err)
		}
		names, available := backup.ParseDatabaseList(output)
		if !available {
			continue
		}
		for _, name := range names {
			if item.DatabaseName != "*" && name != item.DatabaseName {
				continue
			}
			result = append(result, resolvedDatabase{name: name, engine: engine})
		}
	}

	if item.DatabaseName != "*" && len(result) > 1 {
		return nil, fmt.Errorf("database %q exists in more than one engine; select MySQL/MariaDB or PostgreSQL explicitly", item.DatabaseName)
	}
	if len(result) == 0 {
		if item.DatabaseName == "*" {
			return nil, fmt.Errorf("no accessible MySQL/MariaDB or PostgreSQL databases were found")
		}
		return nil, fmt.Errorf("database %q was not found or is not accessible", item.DatabaseName)
	}
	return result, nil
}

func (s *AppService) findProfile(profileID string) (model.Profile, error) {
	if strings.TrimSpace(profileID) == "" {
		return model.Profile{}, fmt.Errorf("profile ID is required")
	}
	for _, profile := range s.store.Snapshot().Profiles {
		if profile.ID == profileID {
			if len(profile.Items) == 0 {
				profile.Items = legacyBackupItems(profile)
				if len(profile.Items) == 0 {
					for _, preset := range s.GetProfileOptions().Presets {
						if preset.ID == profile.Preset {
							profile.Items = preset.Items
							break
						}
					}
				}
			}
			for i := range profile.Items {
				if profile.Items[i].ID == "" {
					profile.Items[i].ID = uuid.NewSHA1(uuid.NameSpaceURL, []byte(fmt.Sprintf("%s:%d", profile.ID, i))).String()
				}
			}
			return profile, nil
		}
	}
	return model.Profile{}, fmt.Errorf("profile %q was not found", profileID)
}

func (s *AppService) findServer(serverID string) (model.Server, error) {
	if strings.TrimSpace(serverID) == "" {
		return model.Server{}, fmt.Errorf("server ID is required")
	}
	for _, server := range s.store.Snapshot().Servers {
		if server.ID == serverID {
			return server, nil
		}
	}
	return model.Server{}, fmt.Errorf("server %q was not found", serverID)
}

func backupTaskDisplayName(task backupTask) string {
 switch task.kind { case "system-open-go-panel": return "Open Go Panel — конфигурация"; case "system-open-go-panel-database": return "Open Go Panel — SQLite" }
	if task.kind == "database-globals" {
		if task.engine == model.DatabaseEnginePostgreSQL {
			return "PostgreSQL roles"
		}
		return "MySQL users and grants"
	}
	return task.item.Name
}

func backupTaskProgressName(task backupTask) string {
	name := backupTaskDisplayName(task)
	if task.databaseName != "" && task.databaseName != name {
		return name + " / " + task.databaseName
	}
	return name
}


func backupTaskStream(
	ctx context.Context,
	resticClient *restic.Client,
	sshConfig sshclient.Config,
	filename string,
	host string,
	tags []string,
	command string,
) (restic.Snapshot, error) {
	const maxAttempts = 2

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return restic.Snapshot{}, err
		}

		remote, _, err := sshclient.Dial(sshConfig)
		if err != nil {
			if attempt == maxAttempts || !sshclient.IsRetryableTransportError(err) {
				return restic.Snapshot{}, &backupConnectionError{err: err, retryAttempted: attempt > 1}
			}
		} else {
			snapshot, backupErr := resticClient.BackupStream(ctx, filename, host, tags, func(destination io.Writer) error {
				return remote.StreamCommand(ctx, command, progressWriter{destination})
			})
			_ = remote.Close()
			if backupErr == nil {
				return snapshot, nil
			}
			if ctx.Err() != nil {
				return restic.Snapshot{}, ctx.Err()
			}
			if !sshclient.IsRetryableTransportError(backupErr) {
				return restic.Snapshot{}, backupErr
			}
			if attempt == maxAttempts {
				return restic.Snapshot{}, &backupConnectionError{err: backupErr, retryAttempted: true}
			}
		}

		progressMu.Lock()
		backupProgress.Stage = "Повторное подключение SSH (попытка 2/2)"
		progressMu.Unlock()

		retryDelay := time.NewTimer(time.Second)
		select {
		case <-ctx.Done():
			retryDelay.Stop()
			return restic.Snapshot{}, ctx.Err()
		case <-retryDelay.C:
		}
	}

	return restic.Snapshot{}, fmt.Errorf("SSH backup stream retry limit was exceeded")
}

func sourceFormatForTask(task backupTask) string {
	if task.remoteFilesystem {
		return "restic-filesystem"
	}
	return ""
}

func serverResticPath(home, architecture string) (string, error) {
	home = strings.TrimSpace(home)
	if !path.IsAbs(home) || strings.ContainsAny(home, string([]byte{0, 10, 13})) {
		return "", fmt.Errorf("source server returned an invalid home directory")
	}
	if architecture != "x86_64" && architecture != "aarch64" && architecture != "amd64" && architecture != "arm64" {
		return "", fmt.Errorf("remote Restic is not available for Linux architecture %q", architecture)
	}
	return path.Join(home, ".local", "share", "vps-backup", "tools", "restic", restic.BundledVersion(), "restic"), nil
}

func quoteRemoteShell(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

func latestTaskParentSnapshot(snapshots []restic.Snapshot, profileID, serverID string, task backupTask) (restic.Snapshot, bool) {
	var latest restic.Snapshot
	found := false
	for _, snapshot := range snapshots {
		if !containsTag(snapshot.Tags, "profile:"+profileID) ||
			!containsTag(snapshot.Tags, "server:"+serverID) ||
			!containsTag(snapshot.Tags, "item:"+task.item.ID) ||
			!containsTag(snapshot.Tags, "kind:"+task.kind) ||
			containsTag(snapshot.Tags, "kind:manifest") ||
			!snapshotMatchesTaskSources(snapshot, task.sourcePaths) {
			continue
		}
		if !found || snapshot.Time.After(latest.Time) {
			latest = snapshot
			found = true
		}
	}
	return latest, found
}


func snapshotMatchesTaskSources(snapshot restic.Snapshot, sourcePaths []string) bool {
	for _, snapshotPath := range snapshot.Paths {
		snapshotPath = path.Clean(snapshotPath)
		for _, sourcePath := range sourcePaths {
			sourcePath = path.Clean(sourcePath)
			if sourcePath == snapshotPath {
				return true
			}
			if matched, err := path.Match(sourcePath, snapshotPath); err == nil && matched {
				return true
			}
		}
	}
	return false
}

func backupRemoteFilesystemTask(
	ctx context.Context,
	resticClient *restic.Client,
	sshConfig sshclient.Config,
	localRESTAddress string,
	remoteHome string,
	remoteResticPath string,
	profileID string,
	password string,
	host string,
	tags []string,
	parentSnapshotID string,
	task backupTask,
) (restic.Snapshot, error) {
	const maxAttempts = 2
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return restic.Snapshot{}, err
		}
		remote, _, err := sshclient.Dial(sshConfig)
		if err != nil {
			if attempt == maxAttempts || !sshclient.IsRetryableTransportError(err) {
				return restic.Snapshot{}, &backupConnectionError{err: err, retryAttempted: attempt > 1}
			}
		} else {
			forward, forwardErr := remote.ForwardLocal(ctx, localRESTAddress)
			if forwardErr != nil {
				_ = remote.Close()
				if sshclient.IsRetryableTransportError(forwardErr) && attempt < maxAttempts {
					if err := waitForBackupRetry(ctx); err != nil {
						return restic.Snapshot{}, err
					}
					continue
				}
				if sshclient.IsRetryableTransportError(forwardErr) {
					return restic.Snapshot{}, &backupConnectionError{err: forwardErr, retryAttempted: attempt > 1}
				}
				return restic.Snapshot{}, fmt.Errorf("open reverse SSH tunnel to local Restic repository: %w", forwardErr)
			}
			credentialDirectory := path.Join(remoteHome, ".cache", "vps-backup", "credentials")
			_, mkdirErr := remote.RunCommand(ctx, "umask 077; mkdir -p -- "+quoteRemoteShell(credentialDirectory)+" && chmod 700 -- "+quoteRemoteShell(credentialDirectory))
			if mkdirErr != nil {
				_ = forward.Close()
				_ = remote.Close()
				if sshclient.IsRetryableTransportError(mkdirErr) && attempt < maxAttempts {
					if err := waitForBackupRetry(ctx); err != nil {
						return restic.Snapshot{}, err
					}
					continue
				}
				if sshclient.IsRetryableTransportError(mkdirErr) {
					return restic.Snapshot{}, &backupConnectionError{err: mkdirErr, retryAttempted: attempt > 1}
				}
				return restic.Snapshot{}, fmt.Errorf("prepare temporary Restic credentials directory: %w", mkdirErr)
			}
			staleCredentialsCommand := "find "+quoteRemoteShell(credentialDirectory)+" -maxdepth 1 -type f -name 'restic-*.password' -mmin +10080 -delete"
			if _, cleanupErr := remote.RunCommand(ctx, staleCredentialsCommand); cleanupErr != nil {
				_ = forward.Close()
				_ = remote.Close()
				if sshclient.IsRetryableTransportError(cleanupErr) && attempt < maxAttempts {
					if err := waitForBackupRetry(ctx); err != nil {
						return restic.Snapshot{}, err
					}
					continue
				}
				if sshclient.IsRetryableTransportError(cleanupErr) {
					return restic.Snapshot{}, &backupConnectionError{err: cleanupErr, retryAttempted: attempt > 1}
				}
				return restic.Snapshot{}, fmt.Errorf("clean stale temporary Restic credentials: %w", cleanupErr)
			}
			passwordFile := path.Join(credentialDirectory, "restic-"+uuid.NewString()+".password")
			if uploadErr := remote.UploadFile(ctx, passwordFile, []byte(password), 0600); uploadErr != nil {
				_ = remote.RemoveFile(passwordFile)
				_ = forward.Close()
				_ = remote.Close()
				if sshclient.IsRetryableTransportError(uploadErr) && attempt < maxAttempts {
					if err := waitForBackupRetry(ctx); err != nil {
						return restic.Snapshot{}, err
					}
					continue
				}
				if sshclient.IsRetryableTransportError(uploadErr) {
					return restic.Snapshot{}, &backupConnectionError{err: uploadErr, retryAttempted: attempt > 1}
				}
				return restic.Snapshot{}, fmt.Errorf("upload temporary Restic repository password: %w", uploadErr)
			}
			repositoryURL := "rest:http://" + forward.RemoteAddress() + "/"
			cacheDirectory := path.Join(remoteHome, ".cache", "vps-backup", "restic", profileID)
			command, commandErr := backup.BuildResticBackupCommand(backup.ResticBackupCommand{
				BinaryPath:      remoteResticPath,
				RepositoryURL:   repositoryURL,
				PasswordFile:    passwordFile,
				CacheDirectory:  cacheDirectory,
				Host:            host,
				Tags:            tags,
				ParentSnapshot:  parentSnapshotID,
				ExcludePatterns: task.excludePatterns,
				SourcePaths:     task.sourcePaths,
				ExpandGlobs:     task.expandGlobs,
				RequiresRoot:    task.requiresRoot,
			})
			if commandErr != nil {
				_ = remote.RemoveFile(passwordFile)
				_ = forward.Close()
				_ = remote.Close()
				return restic.Snapshot{}, commandErr
			}
			output := restic.NewBackupOutput(func(status restic.BackupStatus) {
				progressMu.Lock()
				if status.BytesDone > 0 {
					backupProgress.ProcessedBytes = status.BytesDone
				}
				if status.TotalBytes > 0 {
					backupProgress.TotalBytes = status.TotalBytes
				}
				if status.DataAdded > 0 {
					backupProgress.AddedBytes += status.DataAdded
					backupProgress.Bytes += status.DataAdded
				}
				progressMu.Unlock()
			})
			streamErr := remote.StreamCommand(ctx, command, output)
			_ = remote.RemoveFile(passwordFile)
			_ = forward.Close()
			_ = remote.Close()
			if streamErr == nil {
				return output.Snapshot()
			}
			if ctx.Err() != nil {
				return restic.Snapshot{}, ctx.Err()
			}
			if !sshclient.IsRetryableTransportError(streamErr) {
				return restic.Snapshot{}, streamErr
			}
			if attempt == maxAttempts {
				return restic.Snapshot{}, &backupConnectionError{err: streamErr, retryAttempted: true}
			}
			// The remote command may have committed the snapshot just before SSH was lost.
			if snapshots, snapshotErr := resticClient.Snapshots(ctx); snapshotErr == nil {
				if committed, ok := latestSnapshotWithTags(snapshots, tags); ok {
					return committed, nil
				}
			}
		}

		if err := waitForBackupRetry(ctx); err != nil {
			return restic.Snapshot{}, err
		}
	}
	return restic.Snapshot{}, fmt.Errorf("remote Restic backup retry limit was exceeded")
}


func waitForBackupRetry(ctx context.Context) error {
	progressMu.Lock()
	backupProgress.Stage = "Повторное подключение SSH (попытка 2/2)"
	progressMu.Unlock()
	retryDelay := time.NewTimer(time.Second)
	defer retryDelay.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-retryDelay.C:
		return nil
	}
}

func latestSnapshotWithTags(snapshots []restic.Snapshot, requiredTags []string) (restic.Snapshot, bool) {
	var latest restic.Snapshot
	found := false
	for _, snapshot := range snapshots {
		matches := true
		for _, tag := range requiredTags {
			if !containsTag(snapshot.Tags, tag) {
				matches = false
				break
			}
		}
		if matches && (!found || snapshot.Time.After(latest.Time)) {
			latest = snapshot
			found = true
		}
	}
	return latest, found
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func tagValue(tags []string, prefix string) string {
	for _, tag := range tags {
		if strings.HasPrefix(tag, prefix) {
			return strings.TrimPrefix(tag, prefix)
		}
	}
	return ""
}

func shortServerID(id string) string {
	id = strings.ReplaceAll(id, "-", "")
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func containsTag(tags []string, value string) bool {
	for _, tag := range tags {
		if tag == value {
			return true
		}
	}
	return false
}

type progressWriter struct { destination io.Writer }
func (w progressWriter) Write(p []byte) (int, error) {
	n, err := w.destination.Write(p)
	progressMu.Lock()
	backupProgress.Bytes += int64(n)
	progressMu.Unlock()
	return n, err
}
func (s *AppService) GetBackupProgress(profileID string) model.BackupProgress {
	progressMu.Lock()
	defer progressMu.Unlock()
	if backupProgress.ProfileID != profileID { return model.BackupProgress{} }
	return backupProgress
}
