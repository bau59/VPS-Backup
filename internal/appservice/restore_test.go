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


func TestOpenGoPanelMigrationAllowlist(t *testing.T) {
	allowed := []model.BackupManifestItem{
		{Type: model.BackupItemFiles, Kind: "files"},
		{Type: model.BackupItemDatabase, Kind: "database"},
		{Type: model.BackupItemDatabase, Kind: "database-globals"},
		{Type: model.BackupItemSystem, Kind: "system-applications"},
		{Type: model.BackupItemSystem, Kind: "system-open-go-panel"},
		{Type: model.BackupItemSystem, Kind: "system-open-go-panel-database"},
	}
	for _, item := range allowed {
		if !isOpenGoPanelMigrationItem(item) {
			t.Fatalf("expected item to be allowed: %#v", item)
		}
	}
	for _, item := range []model.BackupManifestItem{
		{Type: model.BackupItemSystem, Kind: "system-caddy"},
		{Type: model.BackupItemSystem, Kind: "system-ssh"},
		{Type: model.BackupItemSystem, Kind: "system-firewall"},
		{Type: model.BackupItemSystem, Kind: "system-docker"},
		{Type: model.BackupItemSystem, Kind: "system-os-config"},
		{Type: model.BackupItemSystem, Kind: "system-users"},
		{Type: model.BackupItemSystem, Kind: "system-systemd"},
		{Type: model.BackupItemSystem, Kind: "system-nginx"},
		{Type: model.BackupItemFiles, Kind: "unexpected"},
	} {
		if isOpenGoPanelMigrationItem(item) {
			t.Fatalf("expected item to be excluded: %#v", item)
		}
	}
}

func TestRestoreItemSelectionSupportsSnapshotAndLegacyItemIDs(t *testing.T) {
	item := model.BackupManifestItem{ItemID: "db-group", SnapshotID: "snapshot-db-2"}
	if !restoreItemSelected(item, map[string]struct{}{"snapshot-db-2": {}}) {
		t.Fatal("snapshot selection should select the exact database stream")
	}
	if !restoreItemSelected(item, map[string]struct{}{"db-group": {}}) {
		t.Fatal("legacy item selection should select all streams for the item")
	}
	if restoreItemSelected(item, map[string]struct{}{"another-snapshot": {}}) {
		t.Fatal("unselected database stream must remain unselected")
	}
}
