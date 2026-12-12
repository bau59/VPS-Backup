package appservice

import (
	"testing"
	"time"
)

func TestSnapshotValidationCacheTTLAndIsolation(t *testing.T) {
	service := &AppService{}
	now := time.Now()
	key := "profile\x00/storage/path\x00snapshot"

	if service.snapshotValidationCached(key, now) {
		t.Fatal("cache unexpectedly contains an unvalidated snapshot")
	}
	service.rememberSnapshotValidation(key, now)
	if !service.snapshotValidationCached(key, now.Add(snapshotValidationCacheTTL-time.Second)) {
		t.Fatal("cached snapshot validation expired too early")
	}
	if service.snapshotValidationCached("another-profile\x00/storage/path\x00snapshot", now) {
		t.Fatal("snapshot validation leaked across profile keys")
	}
	if service.snapshotValidationCached(key, now.Add(snapshotValidationCacheTTL)) {
		t.Fatal("cached snapshot validation remained valid after its TTL")
	}
}
