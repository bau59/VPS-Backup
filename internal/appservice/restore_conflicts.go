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
	report := model.RestoreConflictReport{CheckedAt:time.Now().UTC(),Items:[]model.RestoreConflict{}}
	profile, err := s.findProfile(profileID)
	if err != nil { return report, err }
	server, err := s.findServer(serverID)
	if err != nil { return report, err }
	report.ServerName = server.Name
	password, err := s.vault.Get(profile.ID, resticPasswordSecret)
	if err != nil { return report, fmt.Errorf("Restic repository is locked; enter its password first") }
	client, err := restic.New(profile.StoragePath,password)
	if err != nil { return report, err }
	ctx, cancel := context.WithTimeout(context.Background(),5*time.Minute)
	defer cancel()
	manifest, err := loadBackupRunManifest(ctx,client,profile,manifestSnapshotID)
	if err != nil { return report, err }

	cfg, err := s.sshConfig(model.ServerInput{
		ID:server.ID,Host:server.Host,Port:server.Port,Username:server.Username,
		AuthMethod:server.AuthMethod,PrivateKeyPath:server.PrivateKeyPath,
		HostKeyFingerprint:server.HostKeyFingerprint,
	})
	if err != nil { return report, err }
	remote, _, err := sshclient.Dial(cfg)
	if err != nil { return report, err }
	defer remote.Close()
	info, err := remote.Inspect()
	if err != nil { return report, err }
	if info.UID != "0" { return report, fmt.Errorf("restore conflict check requires root SSH access") }

	selected := make(map[string]struct{},len(itemIDs))
	for _, id := range itemIDs { selected[id]=struct{}{} }
	overrideByID := make(map[string]model.RestoreOverride,len(overrides))
	for _, override := range overrides { overrideByID[override.ItemID]=override }
	seen := make(map[string]struct{})
	add := func(item model.BackupManifestItem,target,status,message string) {
		report.Items=append(report.Items,model.RestoreConflict{ItemID:item.ItemID,Name:item.Name,Target:target,Status:status,Message:message})
		if status=="conflict" { report.Conflicts++ }
		if status=="warning" { report.Warnings++ }
	}
	for _, item := range manifest.Items {
		if item.Skipped { continue }
		if len(selected)>0 { if _,ok:=selected[item.ItemID]; !ok { continue } }
		key:=item.ItemID+":"+item.Kind
		if _,ok:=seen[key];ok { continue }
		seen[key]=struct{}{}
		override:=overrideByID[item.ItemID]
		switch item.Type {
		case model.BackupItemFiles:
			target:=item.RestorePath
			if override.RestorePath!="" { target=override.RestorePath }
			command,buildErr:=backup.BuildSourceCheckCommand(target)
			if buildErr!=nil { add(item,target,"warning",buildErr.Error());continue }
			output,runErr:=remote.RunCommand(ctx,command)
			if runErr!=nil { add(item,target,"warning",runErr.Error()) } else if strings.TrimSpace(output)=="missing" {
				add(item,target,"ok","Целевой путь отсутствует.")
			} else {
				add(item,target,"conflict","Целевой путь уже существует. Перед заменой будет создана резервная копия.")
			}
		case model.BackupItemDatabase:
			if item.DatabaseName=="" {
				add(item,"глобальные роли/пользователи","warning","Восстановление изменит существующие учётные записи СУБД.")
				continue
			}
			target:=item.RestoreDatabaseName
			if override.RestoreDatabaseName!="" { target=override.RestoreDatabaseName }
			if target=="" { target=item.DatabaseName }
			command,buildErr:=backup.BuildDatabaseListCommand(item.DatabaseEngine)
			if buildErr!=nil { add(item,target,"warning",buildErr.Error());continue }
			output,runErr:=remote.RunCommand(ctx,command)
			if runErr!=nil { add(item,target,"warning",runErr.Error());continue }
			names,available:=backup.ParseDatabaseList(output)
			if !available { add(item,target,"warning","Не удалось получить список баз на целевом сервере.");continue }
			exists:=false
			for _,name:=range names { if name==target { exists=true;break } }
			if exists { add(item,target,"conflict","База уже существует и будет удалена и создана заново перед импортом.") } else {
				add(item,target,"ok","Целевая база не существует.")
			}
		case model.BackupItemSystem:
			add(item,item.SourcePath,"warning","Системный компонент может перезаписать существующие файлы. Полного отката системного архива нет.")
		}
	}
	return report,nil
}
