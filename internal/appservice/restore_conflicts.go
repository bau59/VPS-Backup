package appservice

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/bau59/vps-backup/internal/backup"
	"github.com/bau59/vps-backup/internal/model"
	"github.com/bau59/vps-backup/internal/restic"
	"github.com/bau59/vps-backup/internal/sshclient"
)

func (s *AppService) CheckRestoreConflicts(serverID, profileID, manifestSnapshotID string, itemIDs []string, overrides []model.RestoreOverride) (model.RestoreConflictReport, error) {
	report := model.RestoreConflictReport{CheckedAt: time.Now().UTC(), Items: []model.RestoreConflict{}}
	profile, err := s.findProfile(profileID)
	if err != nil {
		return report, err
	}
	server, err := s.findServer(serverID)
	if err != nil {
		return report, err
	}
	report.ServerName = server.Name
	password, err := s.vault.Get(profile.ID, resticPasswordSecret)
	if err != nil {
		return report, fmt.Errorf("Restic repository is locked; enter its password first")
	}
	client, err := restic.New(profile.StoragePath, password)
	if err != nil {
		return report, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	manifest, err := loadBackupRunManifest(ctx, client, profile, manifestSnapshotID)
	if err != nil {
		return report, err
	}

	cfg, err := s.sshConfig(model.ServerInput{
		ID: server.ID, Host: server.Host, Port: server.Port, Username: server.Username,
		AuthMethod: server.AuthMethod, PrivateKeyPath: server.PrivateKeyPath,
		HostKeyFingerprint: server.HostKeyFingerprint,
	})
	if err != nil {
		return report, err
	}
	remote, _, err := sshclient.Dial(cfg)
	if err != nil {
		return report, err
	}
	defer remote.Close()
	info, err := remote.Inspect()
	if err != nil {
		return report, err
	}
	if info.UID != "0" {
		return report, fmt.Errorf("restore conflict check requires a root SSH connection to the target VPS")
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
	add := func(item model.BackupManifestItem, target, status, message string) {
		report.Items = append(report.Items, model.RestoreConflict{
			ItemID: item.ItemID, SnapshotID: item.SnapshotID, Name: item.Name,
			Target: target, Status: status, Message: message,
		})
		switch status {
		case "conflict":
			report.Conflicts++
		case "warning":
			report.Warnings++
		case "error":
			report.Errors++
		}
	}
	overrideFor := func(item model.BackupManifestItem) model.RestoreOverride {
		if value, ok := overrideBySnapshotID[item.SnapshotID]; ok {
			return value
		}
		return overrideByItemID[item.ItemID]
	}

	ogpReadyChecked := false
	ogpReady := false
	ogpReadyMessage := ""
	checkOpenGoPanel := func() bool {
		if ogpReadyChecked {
			return ogpReady
		}
		ogpReadyChecked = true
		output, checkErr := remote.RunCommand(ctx,
			"if [ -d /var/lib/open-go-panel ] && systemctl cat open-go-panel.service >/dev/null 2>&1; then printf 'ready\\n'; else printf 'missing\\n'; fi")
		if checkErr != nil {
			ogpReadyMessage = checkErr.Error()
			return false
		}
		ogpReady = strings.TrimSpace(output) == "ready"
		if !ogpReady {
			ogpReadyMessage = "На целевом VPS не обнаружена установленная Open Go Panel. Сначала установите панель и повторите проверку."
		}
		return ogpReady
	}

	type databaseState struct {
		names []string
		ok bool
		err error
	}
	databaseStates := make(map[string]databaseState)
	getDatabaseState := func(engine string) databaseState {
		if state, ok := databaseStates[engine]; ok {
			return state
		}
		command, buildErr := backup.BuildDatabaseListCommand(engine)
		if buildErr != nil {
			state := databaseState{err: buildErr}
			databaseStates[engine] = state
			return state
		}
		output, runErr := remote.RunCommand(ctx, command)
		if runErr != nil {
			state := databaseState{err: runErr}
			databaseStates[engine] = state
			return state
		}
		names, available := backup.ParseDatabaseList(output)
		state := databaseState{names: names, ok: available}
		if !available {
			state.err = fmt.Errorf("%s не установлен или служба не запущена на целевом VPS", engine)
		}
		databaseStates[engine] = state
		return state
	}

	for _, item := range manifest.Items {
		if item.Skipped || !isOpenGoPanelMigrationItem(item) || !restoreItemSelected(item, selected) {
			continue
		}
		override := overrideFor(item)
		switch item.Type {
		case model.BackupItemFiles:
			target := item.RestorePath
			if override.RestorePath != "" {
				target = override.RestorePath
			}
			if _, buildErr := backup.BuildFileRestoreCommand(item.SourcePath, target, item.SourceIsDir); buildErr != nil {
				add(item, target, "error", buildErr.Error())
				continue
			}
			command, buildErr := backup.BuildSourceCheckCommand(target)
			if buildErr != nil {
				add(item, target, "error", buildErr.Error())
				continue
			}
			output, runErr := remote.RunCommand(ctx, command)
			if runErr != nil {
				add(item, target, "error", runErr.Error())
			} else if strings.TrimSpace(output) == "missing" {
				add(item, target, "ok", "Целевой путь отсутствует.")
			} else if strings.TrimSpace(output) == "readable" {
				add(item, target, "conflict", "Путь уже существует. Перед заменой текущая папка будет сохранена рядом.")
			} else {
				add(item, target, "error", "Целевой путь существует, но недоступен для чтения root.")
			}

		case model.BackupItemDatabase:
			state := getDatabaseState(item.DatabaseEngine)
			if !state.ok {
				message := "Не удалось проверить СУБД на целевом VPS."
				if state.err != nil {
					message = state.err.Error()
				}
				add(item, item.DatabaseName, "error", message)
				continue
			}
			if item.Kind == "database-globals" {
				add(item, "пользователи и права СУБД", "warning", "Будут восстановлены пользователи и права доступа из резервной копии. Совпадающие учётные записи будут заменены.")
				continue
			}
			target := item.RestoreDatabaseName
			if override.RestoreDatabaseName != "" {
				target = override.RestoreDatabaseName
			}
			if target == "" {
				target = item.DatabaseName
			}
			if _, buildErr := backup.BuildDatabaseRestoreCommand(item.DatabaseEngine, target); buildErr != nil {
				add(item, target, "error", buildErr.Error())
				continue
			}
			exists := false
			for _, name := range state.names {
				if name == target {
					exists = true
					break
				}
			}
			if exists {
				add(item, target, "conflict", "База уже существует и будет удалена и создана заново перед импортом.")
			} else {
				add(item, target, "ok", "Целевая база не существует.")
			}

		case model.BackupItemSystem:
			switch item.Kind {
			case "system-applications":
				output, runErr := remote.RunCommand(ctx,
					"for p in /home /srv /var/www /opt; do if [ -e \"$p\" ] || [ -L \"$p\" ]; then printf '%s\\n' \"$p\"; fi; done")
				if runErr != nil {
					add(item, "/home, /srv, /var/www, /opt", "error", runErr.Error())
				} else if strings.TrimSpace(output) != "" {
					add(item, "/home, /srv, /var/www, /opt", "conflict", "Архив проектов восстановит исходную структуру каталогов. Tar сохранит заменяемые файлы в нумерованных резервных копиях рядом.")
				} else {
					add(item, "/home, /srv, /var/www, /opt", "ok", "Каталоги проектов ещё не существуют.")
				}
			case "system-open-go-panel":
				if !checkOpenGoPanel() {
					add(item, "/etc/open-go-panel и данные панели", "error", ogpReadyMessage)
					continue
				}
				output, runErr := remote.RunCommand(ctx,
					"for p in /etc/open-go-panel /var/lib/open-go-panel/apps.json /var/lib/open-go-panel/databases.json /var/lib/open-go-panel/caddy-sites.json /var/lib/open-go-panel/runners /var/lib/open-go-panel/env; do if [ -e \"$p\" ] || [ -L \"$p\" ]; then printf '%s\\n' \"$p\"; fi; done")
				if runErr != nil {
					add(item, "/etc/open-go-panel и данные панели", "error", runErr.Error())
				} else if strings.TrimSpace(output) != "" {
					add(item, "/etc/open-go-panel и данные панели", "conflict", "Настройки Open Go Panel будут заменены; текущие файлы сохранятся в .pre-restore.")
				} else {
					add(item, "/etc/open-go-panel и данные панели", "ok", "Настройки панели ещё не существуют.")
				}
			case "system-open-go-panel-database":
				if !checkOpenGoPanel() {
					add(item, "/var/lib/open-go-panel/panel.db", "error", ogpReadyMessage)
					continue
				}
				output, runErr := remote.RunCommand(ctx, "if [ -e /var/lib/open-go-panel/panel.db ]; then printf 'present\\n'; else printf 'missing\\n'; fi")
				if runErr != nil {
					add(item, "/var/lib/open-go-panel/panel.db", "error", runErr.Error())
				} else if strings.TrimSpace(output) == "present" {
					add(item, "/var/lib/open-go-panel/panel.db", "conflict", "База панели будет заменена; текущая копия сохранится рядом с .pre-restore.")
				} else {
					add(item, "/var/lib/open-go-panel/panel.db", "ok", "База панели ещё не существует.")
				}
			}
		}
	}
	return report, nil
}
