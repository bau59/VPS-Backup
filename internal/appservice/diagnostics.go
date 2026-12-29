package appservice

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/bau59/vps-backup/internal/backup"
	"github.com/bau59/vps-backup/internal/model"
	"github.com/bau59/vps-backup/internal/restic"
	"github.com/bau59/vps-backup/internal/sshclient"
)

func (s *AppService) CheckProfile(profileID string) (report model.PreflightReport, resultErr error) {
	started := time.Now().UTC()
	profileForLog, _ := s.findProfile(profileID)
	serverName := ""
	if server, err := s.findServer(profileForLog.ServerID); err == nil { serverName = server.Name }
	defer func() {
		status, message := "success", "Предварительная проверка завершена."
		if resultErr != nil { status, message = "error", resultErr.Error() } else if report.Errors > 0 { status, message = "error", fmt.Sprintf("Найдено ошибок: %d, предупреждений: %d", report.Errors, report.Warnings) } else if report.Warnings > 0 { status, message = "warning", fmt.Sprintf("Проверка завершена с предупреждениями: %d", report.Warnings) }
		s.recordOperation("preflight", profileForLog, serverName, status, message, started, 0)
	}()
	profile, err := s.findProfile(profileID)
	if err != nil { return model.PreflightReport{}, err }
	server, err := s.findServer(profile.ServerID)
	if err != nil { return model.PreflightReport{}, err }
	report = model.PreflightReport{
		ProfileID: profile.ID, ProfileName: profile.Name, ServerName: server.Name,
		CheckedAt: time.Now().UTC(), Checks: []model.PreflightCheck{},
	}
	add := func(name, status, message string) {
		report.Checks = append(report.Checks, model.PreflightCheck{Name:name, Status:status, Message:message})
		switch status { case "ok": report.Passed++; case "warning": report.Warnings++; default: report.Errors++ }
	}

	var freeBytes uint64
	if info, statErr := os.Stat(profile.StoragePath); statErr != nil || !info.IsDir() {
		add("Локальное хранилище", "error", "Папка хранения недоступна: "+profile.StoragePath)
	} else if free, freeErr := diskFreeBytes(profile.StoragePath); freeErr != nil {
		add("Свободное место", "warning", freeErr.Error())
	} else {
		freeBytes = free
		report.FreeBytes = free
		add("Свободное место", "ok", fmt.Sprintf("Свободно %s", formatSize(free)))
	}

	repositoryStatus, repoErr := s.GetProfileRepositoryStatus(profile.ID)
	if repoErr != nil {
		add("Restic", "error", repoErr.Error())
	} else if !repositoryStatus.Initialized {
		add("Restic", "warning", "Репозиторий ещё не создан.")
	} else if repositoryStatus.Busy {
		add("Restic", "warning", repositoryStatus.Message)
	} else if !repositoryStatus.Unlocked {
		add("Restic", "error", "Репозиторий заблокирован. Введите пароль перед запуском.")
	} else {
		add("Restic", "ok", fmt.Sprintf("Репозиторий разблокирован, снимков: %d", repositoryStatus.SnapshotCount))
	}

	cfg, err := s.sshConfig(model.ServerInput{
		ID:server.ID, Host:server.Host, Port:server.Port, Username:server.Username,
		AuthMethod:server.AuthMethod, PrivateKeyPath:server.PrivateKeyPath,
		HostKeyFingerprint:server.HostKeyFingerprint,
	})
	if err != nil { add("SSH", "error", err.Error()); return finishPreflight(report), nil }
	remote, _, err := sshclient.Dial(cfg)
	if err != nil { add("SSH", "error", err.Error()); return finishPreflight(report), nil }
	defer remote.Close()
	remoteCtx, remoteCancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer remoteCancel()
	add("SSH", "ok", "Подключение установлено.")
	if output, tarErr := remote.RunCommand(remoteCtx, "command -v tar >/dev/null 2>&1 && printf 'available\\n' || printf 'missing\\n'"); tarErr != nil || strings.TrimSpace(output) != "available" {
		add("tar для восстановления", "error", "На сервере не найден tar; восстановление файловых снимков будет недоступно.")
	} else {
		add("tar для восстановления", "ok", "Доступен.")
	}
	serverInfo, inspectErr := remote.Inspect()
	if inspectErr != nil {
		add("Restic на VPS", "error", inspectErr.Error())
	} else if installed, version, _, checkErr := inspectRemoteRestic(remoteCtx, remote, serverInfo); checkErr != nil {
		add("Restic на VPS", "error", checkErr.Error())
	} else if !installed {
		add("Restic на VPS", "error", "Установите Restic "+restic.BundledVersion()+" через форму подключения сервера.")
	} else {
		add("Restic на VPS", "ok", "Установлен: "+version)
	}
	if _, forwardErr := checkReverseForward(remoteCtx, remote); forwardErr != nil {
		add("Обратный SSH-туннель", "error", forwardErr.Error())
	} else {
		add("Обратный SSH-туннель", "ok", "Разрешён; локальный REST backend будет доступен только через SSH.")
	}
	home, homeErr := remote.RunCommand(remoteCtx, "printf '%s\\n' \"$HOME\"")
	if homeErr != nil {
		add("SFTP", "error", homeErr.Error())
	} else if _, sftpErr := checkSFTP(remoteCtx, remote, strings.TrimSpace(home)); sftpErr != nil {
		add("SFTP", "error", sftpErr.Error())
	} else {
		add("SFTP", "ok", "Доступен для временных учётных файлов.")
	}

	uid, uidErr := remote.RunCommand(remoteCtx, "id -u")
	isRoot := uidErr == nil && strings.TrimSpace(uid) == "0"
	hasSystem := false
	for _, item := range profile.Items {
		switch item.Type {
		case model.BackupItemFiles:
			sizeCommand, sizeErr := backup.BuildSourceSizeCommand(item.SourcePath)
			if sizeErr == nil {
				if output, sizeRunErr := remote.RunCommand(remoteCtx, sizeCommand); sizeRunErr == nil {
					if value, parseErr := strconv.ParseUint(strings.TrimSpace(output), 10, 64); parseErr == nil { report.EstimatedBytes += value }
				}
			}
			command, buildErr := backup.BuildSourceCheckCommand(item.SourcePath)
			if buildErr != nil { add(item.Name, "error", buildErr.Error()); continue }
			output, runErr := remote.RunCommand(remoteCtx, command)
			if runErr != nil { add(item.Name, "error", runErr.Error()) } else if strings.TrimSpace(output) == "readable" {
				add(item.Name, "ok", "Источник существует и доступен для чтения.")
			} else {
				add(item.Name, "error", "Источник отсутствует или недоступен для чтения: "+item.SourcePath)
			}
		case model.BackupItemDatabase:
			dumpCheck, dumpCheckErr := backup.BuildDatabaseDumpCheckCommand(item.DatabaseEngine)
			if dumpCheckErr != nil { add(item.Name, "error", dumpCheckErr.Error()); continue }
			dumpOutput, dumpRunErr := remote.RunCommand(remoteCtx, dumpCheck)
			if dumpRunErr != nil || strings.TrimSpace(dumpOutput) != "available" {
				add(item.Name, "error", "Утилита экспорта базы не установлена на сервере.")
				continue
			}
			command, buildErr := backup.BuildDatabaseListCommand(item.DatabaseEngine)
			if buildErr != nil { add(item.Name, "error", buildErr.Error()); continue }
			output, runErr := remote.RunCommand(remoteCtx, command)
			if runErr != nil { add(item.Name, "error", runErr.Error()); continue }
			names, available := backup.ParseDatabaseList(output)
			if !available { add(item.Name, "error", "Клиент СУБД недоступен или сервер базы данных не отвечает."); continue }
			found := false
			for _, name := range names { if item.DatabaseName == "*" || name == item.DatabaseName { found = true; break } }
			if found {
				sizeCommand, sizeErr := backup.BuildDatabaseSizeCommand(item.DatabaseEngine, item.DatabaseName)
				if sizeErr == nil {
					if output, sizeRunErr := remote.RunCommand(remoteCtx, sizeCommand); sizeRunErr == nil {
						if value, parseErr := strconv.ParseUint(strings.TrimSpace(output), 10, 64); parseErr == nil { report.EstimatedBytes += value }
					}
				}
				add(item.Name, "ok", "База данных доступна для резервирования.")
			} else {
				add(item.Name, "error", "Выбранная база не найдена или нет прав на просмотр списка баз.")
			}
		case model.BackupItemSystem:
			hasSystem = true
			command, buildErr := backup.BuildSystemComponentCheckCommand(item.SystemComponent)
			if buildErr != nil { add(item.Name, "error", buildErr.Error()); continue }
			output, runErr := remote.RunCommand(remoteCtx, command)
			if runErr != nil { add(item.Name, "error", runErr.Error()) } else if strings.TrimSpace(output) == "" || strings.TrimSpace(output) == "missing" {
				add(item.Name, "warning", "Компонент не обнаружен на сервере.")
			} else {
				if item.SystemComponent != model.SystemComponentServerFiles {
					sizeCommand, sizeErr := backup.BuildSystemComponentSizeCommand(item.SystemComponent)
					if sizeErr == nil {
					if sizeOutput, sizeRunErr := remote.RunCommand(remoteCtx, sizeCommand); sizeRunErr == nil {
						if value, parseErr := strconv.ParseUint(strings.TrimSpace(sizeOutput), 10, 64); parseErr == nil { report.EstimatedBytes += value }
						}
					}
				}
				add(item.Name, "ok", "Найдено: "+strings.ReplaceAll(strings.TrimSpace(output), "\\n", ", "))
			}
		}
	}
	if hasSystem && !isRoot { add("Права root", "error", "Системные компоненты требуют SSH-подключения root.") }
	if freeBytes > 0 && report.EstimatedBytes > 0 && freeBytes < report.EstimatedBytes {
		add("Свободное место", "warning", "Свободного места меньше оценочного размера выбранных источников. Restic может сжать и дедуплицировать данные, но запас хранилища рекомендуется увеличить.")
	}
	return finishPreflight(report), nil
}

func finishPreflight(report model.PreflightReport) model.PreflightReport { return report }

func (s *AppService) repositoryClient(profileID string) (*restic.Client, model.Profile, error) {
	profile, err := s.findProfile(profileID)
	if err != nil { return nil, model.Profile{}, err }
	password, err := s.vault.Get(profile.ID, resticPasswordSecret)
	if err != nil { return nil, profile, fmt.Errorf("Restic repository is locked; enter its password first") }
	client, err := restic.New(profile.StoragePath, password)
	if err != nil { return nil, profile, err }
	if !client.RepositoryExists() { return nil, profile, fmt.Errorf("Restic repository is not initialized") }
	return client, profile, nil
}

func retentionArgs(policy model.RetentionPolicy) ([]string, error) {
	values := []struct{name string; value int}{
		{"--keep-last",policy.KeepLast},{"--keep-daily",policy.KeepDaily},
		{"--keep-weekly",policy.KeepWeekly},{"--keep-monthly",policy.KeepMonthly},
		{"--keep-yearly",policy.KeepYearly},
	}
	args := []string{}
	total := 0
	for _, item := range values {
		if item.value < 0 || item.value > 9999 { return nil, fmt.Errorf("retention values must be between 0 and 9999") }
		if item.value > 0 { args = append(args,item.name,fmt.Sprint(item.value)); total += item.value }
	}
	if total == 0 { return nil, fmt.Errorf("at least one retention rule must be greater than zero") }
	return args,nil
}

func (s *AppService) PreviewProfileRetention(profileID string) (model.RetentionPreview, error) {
	if !backupRunMu.TryLock() { return model.RetentionPreview{}, fmt.Errorf("another backup or restore operation is already running") }
	defer backupRunMu.Unlock()
	unlockOperation, lockErr := s.store.AcquireOperationLock()
	if lockErr != nil { return model.RetentionPreview{}, lockErr }
	defer unlockOperation()
	if err := s.store.Reload(); err != nil { return model.RetentionPreview{}, err }
	client, profile, err := s.repositoryClient(profileID)
	if err != nil { return model.RetentionPreview{}, err }
	if err := s.store.Reload(); err != nil { return model.RetentionPreview{}, err }
	if _, pending := s.store.Snapshot().PendingBackups[profileID]; pending { return model.RetentionPreview{}, fmt.Errorf("complete the interrupted backup before retention") }
	args, err := retentionArgs(defaultRetentionPolicy(profile.Retention))
	if err != nil { return model.RetentionPreview{}, err }
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	args = append([]string{"--dry-run"}, args...)
	output, err := client.Forget(ctx, args...)
	if err != nil { return model.RetentionPreview{}, err }
	summary, parseErr := restic.ParseForgetSummary(output)
	if parseErr != nil { return model.RetentionPreview{ProfileID:profile.ID, Output:string(output)}, fmt.Errorf("decode Restic retention preview: %w", parseErr) }
	preview := model.RetentionPreview{ProfileID:profile.ID, ToRemove:[]model.BackupSnapshot{}, ToKeep:[]model.BackupSnapshot{}, Output:string(output)}
	for _, snapshot := range summary.Remove { preview.ToRemove = append(preview.ToRemove, toBackupSnapshot(snapshot)) }
	for _, snapshot := range summary.Keep { preview.ToKeep = append(preview.ToKeep, toBackupSnapshot(snapshot)) }
	return preview,nil
}

func (s *AppService) ApplyProfileRetention(profileID string) (model.RetentionPreview, error) {
	started := time.Now().UTC()
	if !backupRunMu.TryLock() { return model.RetentionPreview{}, fmt.Errorf("another backup or restore operation is already running") }
	defer backupRunMu.Unlock()
	unlockOperation, lockErr := s.store.AcquireOperationLock()
	if lockErr != nil { return model.RetentionPreview{}, lockErr }
	defer unlockOperation()
	if err := s.store.Reload(); err != nil { return model.RetentionPreview{}, err }
	client, profile, err := s.repositoryClient(profileID)
	if err != nil { return model.RetentionPreview{}, err }
	if err := s.store.Reload(); err != nil { return model.RetentionPreview{}, err }
	if _, pending := s.store.Snapshot().PendingBackups[profileID]; pending { return model.RetentionPreview{}, fmt.Errorf("complete the interrupted backup before retention") }
	args, err := retentionArgs(defaultRetentionPolicy(profile.Retention))
	if err != nil { return model.RetentionPreview{}, err }
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
	defer cancel()
	output, err := client.Forget(ctx, args...)
	if err == nil { err = client.Prune(ctx) }
	status, message := "success", "Политика хранения применена."
	if err != nil { status, message = "error", err.Error() }
	s.recordOperation("retention", profile, "", status, message, started, 0)
	if err != nil { return model.RetentionPreview{}, err }
	summary, _ := restic.ParseForgetSummary(output)
	preview := model.RetentionPreview{ProfileID:profile.ID,ToRemove:[]model.BackupSnapshot{},ToKeep:[]model.BackupSnapshot{},Output:string(output)}
	for _, snapshot := range summary.Remove { preview.ToRemove = append(preview.ToRemove,toBackupSnapshot(snapshot)) }
	for _, snapshot := range summary.Keep { preview.ToKeep = append(preview.ToKeep,toBackupSnapshot(snapshot)) }
	return preview,nil
}

func (s *AppService) UnlockProfileRepository(profileID string) error {
	started := time.Now().UTC()
	if !backupRunMu.TryLock() {
		return fmt.Errorf("another backup or restore operation is already running")
	}
	defer backupRunMu.Unlock()
	unlockOperation, err := s.store.AcquireOperationLock()
	if err != nil {
		return err
	}
	defer unlockOperation()
	if err := s.store.Reload(); err != nil {
		return err
	}
	client, profile, err := s.repositoryClient(profileID)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	err = client.UnlockStale(ctx)
	status, message := "success", "Команда снятия устаревших блокировок завершена."
	if err != nil {
		status, message = "error", err.Error()
	}
	s.recordOperation("repository_unlock", profile, "", status, message, started, 0)
	return err
}

func (s *AppService) CheckProfileRepository(profileID, readDataSubset string) error {
	started := time.Now().UTC()
	if !backupRunMu.TryLock() { return fmt.Errorf("another backup or restore operation is already running") }
	defer backupRunMu.Unlock()
	unlockOperation, lockErr := s.store.AcquireOperationLock()
	if lockErr != nil { return  lockErr }
	defer unlockOperation()
	if err := s.store.Reload(); err != nil { return  err }
	client, profile, err := s.repositoryClient(profileID)
	if err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Hour)
		defer cancel()
		err = client.CheckReadDataSubset(ctx, readDataSubset)
	}
	status, message := "success", "Проверка целостности завершена."
	if err != nil { status, message = "error", err.Error() }
	s.recordOperation("integrity_check", profile, "", status, message, started, 0)
	return err
}

func (s *AppService) GetRepositoryStats(profileID string) (model.RepositoryStats, error) {
	client, profile, err := s.repositoryClient(profileID)
	if err != nil { return model.RepositoryStats{}, err }
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	stats, err := client.Stats(ctx)
	if err != nil { return model.RepositoryStats{}, err }
	snapshots, err := client.Snapshots(ctx)
	if err != nil { return model.RepositoryStats{}, err }
	return model.RepositoryStats{ProfileID:profile.ID,TotalSizeBytes:stats.TotalSize,TotalFileCount:stats.TotalFileCount,SnapshotCount:len(snapshots)},nil
}

func toBackupSnapshot(snapshot restic.Snapshot) model.BackupSnapshot {
	return model.BackupSnapshot{ID:snapshot.ID,ShortID:snapshot.ShortID,Time:snapshot.Time,Hostname:snapshot.Hostname,Username:snapshot.Username,Tags:snapshot.Tags,Paths:snapshot.Paths}
}

func formatSize(value uint64) string {
	const unit = 1024
	if value < unit { return fmt.Sprintf("%d B", value) }
	div, exp := uint64(unit), 0
	for n := value / unit; n >= unit; n /= unit { div *= unit; exp++ }
	return fmt.Sprintf("%.1f %ciB", float64(value)/float64(div), "KMGTPE"[exp])
}

func defaultRetentionPolicy(policy model.RetentionPolicy) model.RetentionPolicy {
	if policy.KeepLast == 0 && policy.KeepDaily == 0 && policy.KeepWeekly == 0 && policy.KeepMonthly == 0 && policy.KeepYearly == 0 {
		policy.KeepLast = 7
		policy.KeepDaily = 7
		policy.KeepWeekly = 4
		policy.KeepMonthly = 12
		policy.KeepYearly = 2
	}
	return policy
}
