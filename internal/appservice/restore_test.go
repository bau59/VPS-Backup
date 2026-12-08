package appservice

import (
	"strings"
	"testing"

	"github.com/bau59/vps-backup/internal/model"
)

func TestValidateBackupManifest(t *testing.T) {
	profile := model.Profile{ID: "profile-1", Name: "test"}
	manifest := model.BackupManifest{
		Version: 1,
		RunID: "run-1",
		ProfileID: profile.ID,
		ServerID: "server-1",
		Items: []model.BackupManifestItem{
			{
				ItemID: "files-1",
				Name: "Application files",
				Type: model.BackupItemFiles,
				Kind: "files",
				SourcePath: "/srv/app",
				RestorePath: "/srv/app",
				Filename: "items/files-1/payload.tar",
				SourceIsDir: true,
				SnapshotID: strings.Repeat("a", 64),
			},
			{
				ItemID: "db-1",
				Name: "Application database",
				Type: model.BackupItemDatabase,
				Kind: "database",
				Filename: "items/db-1/database.sql",
				DatabaseEngine: model.DatabaseEngineMySQL,
				DatabaseName: "app",
				RestoreDatabaseName: "app",
				SnapshotID: strings.Repeat("b", 64),
			},
			{
				ItemID: "db-1",
				Name: "MySQL users and grants",
				Type: model.BackupItemDatabase,
				Kind: "database-globals",
				Filename: "items/db-1/mysql-global-users.sql",
				DatabaseEngine: model.DatabaseEngineMySQL,
				DatabaseName: "mysql-global-users",
				RestoreDatabaseName: "mysql-global-users",
				SnapshotID: strings.Repeat("d", 64),
			},
			{
				ItemID: "system-1",
				Name: "Caddy",
				Type: model.BackupItemSystem,
				Kind: "system-caddy",
				Filename: "items/system-1/caddy.tar",
				SystemComponent: model.SystemComponentCaddy,
				SnapshotID: strings.Repeat("c", 64),
			},
			{
				ItemID: "optional-1",
				Name: "Open Go Panel",
				Type: model.BackupItemSystem,
				Kind: "system-open-go-panel",
				Skipped: true,
				SkipReason: "not installed",
			},
		},
	}
	if err := validateBackupManifest(profile, manifest); err != nil {
		t.Fatalf("validateBackupManifest() error = %v", err)
	}
}

func TestValidateBackupManifestRejectsTraversalAndWrongProfile(t *testing.T) {
	profile := model.Profile{ID: "profile-1", Name: "test"}
	base := model.BackupManifest{
		Version: 1,
		RunID: "run-1",
		ProfileID: profile.ID,
		ServerID: "server-1",
		Items: []model.BackupManifestItem{{
			ItemID: "files-1",
			Name: "Application files",
			Type: model.BackupItemFiles,
			Kind: "files",
			SourcePath: "/srv/app",
			RestorePath: "/srv/app",
			Filename: "items/../outside.tar",
			SnapshotID: strings.Repeat("a", 64),
		}},
	}
	if err := validateBackupManifest(profile, base); err == nil {
		t.Fatal("expected traversal filename to be rejected")
	}

	base.Items[0].Filename = "items/files-1/payload.tar"
	base.ProfileID = "another-profile"
	if err := validateBackupManifest(profile, base); err == nil {
		t.Fatal("expected manifest from another profile to be rejected")
	}

	base.ProfileID = profile.ID
	base.Items[0].ItemID = "../outside"
	if err := validateBackupManifest(profile, base); err == nil {
		t.Fatal("expected unsafe manifest item ID to be rejected")
	}
}

func TestRestorePriority(t *testing.T) {
	items := []model.BackupManifestItem{
		{Type: model.BackupItemDatabase, Kind: "database-globals"},
		{Type: model.BackupItemDatabase, Kind: "database"},
		{Type: model.BackupItemFiles, Kind: "files"},
		{Type: model.BackupItemSystem, Kind: "system-server-files"},
		{Type: model.BackupItemSystem, Kind: "system-open-go-panel-database"},
	}
	for i := 1; i < len(items); i++ {
		if restorePriority(items[i-1]) > restorePriority(items[i]) {
			t.Fatalf("restore priorities are not ordered at index %d", i)
		}
	}
}
