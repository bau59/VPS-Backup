package appservice

import (
	"time"

	"github.com/bau59/vps-backup/internal/model"
	"github.com/google/uuid"
)

func (s *AppService) GetOperationLogs(limit int) []model.OperationLog {
	_ = s.store.Reload()
	all := s.store.Operations(500)
	visible := make([]model.OperationLog, 0, len(all))
	for _, operation := range all {
		if operation.Kind == "schedule" { continue }
		visible = append(visible, operation)
		if limit > 0 && len(visible) >= limit { break }
	}
	return visible
}

func (s *AppService) recordOperation(kind string, profile model.Profile, serverName, status, message string, started time.Time, bytes int64, reports ...any) {
	now := time.Now().UTC()
	entry := model.OperationLog{
		ID: uuid.NewString(),
		Kind: kind,
		ProfileID: profile.ID,
		ProfileName: profile.Name,
		ServerName: serverName,
		Status: status,
		Message: message,
		StartedAt: started.UTC(),
		CompletedAt: now,
		DurationMillis: now.Sub(started).Milliseconds(),
		Bytes: bytes,
	}
 for _, report := range reports {
 switch v := report.(type) {
 case model.BackupRunResult: entry.BackupReport=&v
 case model.RestoreRunResult: entry.RestoreReport=&v
 }
 }
 _ = s.store.AppendOperation(entry)
}
