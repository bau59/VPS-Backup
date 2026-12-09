package appservice

import (
	"time"

	"github.com/bau59/vps-backup/internal/model"
	"github.com/google/uuid"
)

func (s *AppService) GetOperationLogs(limit int) []model.OperationLog {
	return s.store.Operations(limit)
}

func (s *AppService) recordOperation(kind string, profile model.Profile, serverName, status, message string, started time.Time, bytes int64) {
	now := time.Now().UTC()
	_ = s.store.AppendOperation(model.OperationLog{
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
	})
}
