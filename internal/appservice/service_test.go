package appservice

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/bau59/vps-backup/internal/config"
	"github.com/bau59/vps-backup/internal/model"
	"github.com/bau59/vps-backup/internal/securestore"
)

func TestValidateServerInput(t *testing.T) {
	input := model.ServerInput{
		Name:       "production",
		Host:       "203.0.113.10",
		Port:       22,
		Username:   "backup",
		AuthMethod: model.AuthPassword,
	}
	if err := validateServerInput(input, false); err != nil {
		t.Fatalf("valid input rejected: %v", err)
	}
	if err := validateServerInput(input, true); err == nil {
		t.Fatal("expected host fingerprint validation error")
	}

	input.HostKeyFingerprint = "SHA256:known-fingerprint"
	if err := validateServerInput(input, true); err != nil {
		t.Fatalf("trusted input rejected: %v", err)
	}
}

func TestSaveProfileNormalizesPaths(t *testing.T) {
	storageDir := t.TempDir()
	store, err := config.OpenAt(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	service := &AppService{store: store, vault: securestore.New()}
	if err := store.UpsertServer(model.Server{ID: "test-server"}); err != nil { t.Fatal(err) }

	profile, err := service.SaveProfile(model.Profile{ServerID: "test-server",
		Name:            "production",
		Preset:          model.ProfilePresetFullVPS,
		StoragePath:     storageDir,
		Items: []model.BackupItem{{Type: model.BackupItemFiles, SourcePath: "/etc"}, {Type: model.BackupItemFiles, SourcePath: "/home"}, {Type: model.BackupItemDatabase, DatabaseName: "*"}},
		Targets:         []string{model.BackupTargetFiles, model.BackupTargetDatabases, model.BackupTargetFiles},
		IncludePaths:    []string{"/etc/", "/home", "/etc"},
		ExcludePatterns: []string{" *.log ", "", "cache/"},
	})
	if err != nil {
		t.Fatalf("SaveProfile() error = %v", err)
	}

	wantPaths := []string{"/etc", "/home"}
	if !reflect.DeepEqual(profile.IncludePaths, wantPaths) {
		t.Fatalf("IncludePaths = %#v, want %#v", profile.IncludePaths, wantPaths)
	}
	wantExcludes := []string{"*.log", "cache/"}
	if !reflect.DeepEqual(profile.ExcludePatterns, wantExcludes) {
		t.Fatalf("ExcludePatterns = %#v, want %#v", profile.ExcludePatterns, wantExcludes)
	}
	wantTargets := []string{model.BackupTargetFiles, model.BackupTargetDatabases}
	if !reflect.DeepEqual(profile.Targets, wantTargets) {
		t.Fatalf("Targets = %#v, want %#v", profile.Targets, wantTargets)
	}
	if profile.Preset != model.ProfilePresetFullVPS {
		t.Fatalf("Preset = %q, want %q", profile.Preset, model.ProfilePresetFullVPS)
	}
	if profile.StoragePath != storageDir {
		t.Fatalf("StoragePath = %q, want %q", profile.StoragePath, storageDir)
	}
}

func TestSaveProfileNormalizesTypedItemsAndDerivesTargets(t *testing.T) {
	store, err := config.OpenAt(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	service := &AppService{store: store, vault: securestore.New()}
	if err := store.UpsertServer(model.Server{ID: "test-server"}); err != nil { t.Fatal(err) }

	profile, err := service.SaveProfile(model.Profile{ServerID: "test-server",
		Name:        "site",
		Preset:      model.ProfilePresetCustom,
		StoragePath: t.TempDir(),
		Items: []model.BackupItem{
			{
				Type:        model.BackupItemFiles,
				SourcePath:  "/srv/site/",
				RestorePath: "/var/www/site/",
			},
			{
				Type:           model.BackupItemDatabase,
				DatabaseEngine: model.DatabaseEngineMySQL,
				DatabaseName:   "site_db",
			},
			{
				Type:            model.BackupItemSystem,
				SystemComponent: model.SystemComponentCaddy,
			},
		},
	})
	if err != nil {
		t.Fatalf("SaveProfile() error = %v", err)
	}
	if len(profile.Items) != 3 {
		t.Fatalf("Items count = %d, want 3", len(profile.Items))
	}
	if profile.Items[0].SourcePath != "/srv/site" || profile.Items[0].RestorePath != "/var/www/site" {
		t.Fatalf("file paths were not normalized: %#v", profile.Items[0])
	}
	if profile.Items[1].RestoreDatabaseName != "site_db" {
		t.Fatalf("RestoreDatabaseName = %q, want source database name", profile.Items[1].RestoreDatabaseName)
	}
	if profile.Items[2].Name != "Caddy" {
		t.Fatalf("system item name = %q, want Caddy", profile.Items[2].Name)
	}
	wantTargets := []string{model.BackupTargetFiles, model.BackupTargetDatabases, model.BackupTargetWebServer}
	if !reflect.DeepEqual(profile.Targets, wantTargets) {
		t.Fatalf("Targets = %#v, want %#v", profile.Targets, wantTargets)
	}
	for _, item := range profile.Items {
		if item.ID == "" {
			t.Fatal("backup item ID was not generated")
		}
	}
}

func TestSaveProfileRejectsInvalidBackupItem(t *testing.T) {
	store, err := config.OpenAt(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	service := &AppService{store: store, vault: securestore.New()}
	if err := store.UpsertServer(model.Server{ID: "test-server"}); err != nil { t.Fatal(err) }

	tests := []struct {
		name string
		item model.BackupItem
	}{
		{
			name: "relative source path",
			item: model.BackupItem{Type: model.BackupItemFiles, SourcePath: "relative", RestorePath: "/restore"},
		},
		{
			name: "relative restore path",
			item: model.BackupItem{Type: model.BackupItemFiles, SourcePath: "/source", RestorePath: "relative"},
		},
		{
			name: "unknown database engine",
			item: model.BackupItem{Type: model.BackupItemDatabase, DatabaseEngine: "sqlite", DatabaseName: "app"},
		},
		{
			name: "unknown system component",
			item: model.BackupItem{Type: model.BackupItemSystem, SystemComponent: "unknown"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := service.SaveProfile(model.Profile{ServerID: "test-server",
				Name:        "invalid",
				StoragePath: t.TempDir(),
				Items:       []model.BackupItem{test.item},
			})
			if err == nil {
				t.Fatal("expected backup item validation error")
			}
		})
	}
}

func TestSaveProfileRejectsRelativePaths(t *testing.T) {
	store, err := config.OpenAt(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	service := &AppService{store: store, vault: securestore.New()}
	if err := store.UpsertServer(model.Server{ID: "test-server"}); err != nil { t.Fatal(err) }

	_, err = service.SaveProfile(model.Profile{ServerID: "test-server",
		Name:         "invalid",
		Targets:      []string{model.BackupTargetFiles},
		StoragePath:  t.TempDir(),
		IncludePaths: []string{"relative/path"},
	})
	if err == nil {
		t.Fatal("expected relative path validation error")
	}
}


func TestSaveProfilesCannotShareStorageDirectory(t *testing.T) {
	storageDir := t.TempDir()
	store, err := config.OpenAt(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	service := &AppService{store: store, vault: securestore.New()}
	if err := store.UpsertServer(model.Server{ID: "test-server"}); err != nil { t.Fatal(err) }

	_, err = service.SaveProfile(model.Profile{ServerID: "test-server",
		Name:        "first",
		StoragePath: storageDir,
		Items:       []model.BackupItem{{Type: model.BackupItemFiles, SourcePath: "/srv/first"}},
	})
	if err != nil {
		t.Fatalf("save first profile: %v", err)
	}

	_, err = service.SaveProfile(model.Profile{ServerID: "test-server",
		Name:        "second",
		StoragePath: storageDir,
		Items:       []model.BackupItem{{Type: model.BackupItemFiles, SourcePath: "/srv/second"}},
	})
	if err == nil || !strings.Contains(err.Error(), "overlaps") {
		t.Fatalf("SaveProfile() error = %v, want shared storage directory error", err)
	}

	nestedPath := filepath.Join(storageDir, "nested")
	if err := os.Mkdir(nestedPath, 0700); err != nil {
		t.Fatal(err)
	}
	_, err = service.SaveProfile(model.Profile{ServerID: "test-server",
		Name:        "nested",
		StoragePath: nestedPath,
		Items:       []model.BackupItem{{Type: model.BackupItemFiles, SourcePath: "/srv/nested"}},
	})
	if err == nil || !strings.Contains(err.Error(), "overlaps") {
		t.Fatalf("SaveProfile() error = %v, want nested storage directory error", err)
	}
}

func TestSaveProfileRequiresStorageDirectory(t *testing.T) {
	store, err := config.OpenAt(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	service := &AppService{store: store, vault: securestore.New()}
	if err := store.UpsertServer(model.Server{ID: "test-server"}); err != nil { t.Fatal(err) }

	_, err = service.SaveProfile(model.Profile{ServerID: "test-server",
		Name:    "missing-storage",
		Targets: []string{model.BackupTargetFiles},
	})
	if err == nil {
		t.Fatal("expected missing storage directory validation error")
	}
}

func TestSaveProfileRejectsNonDirectoryStoragePath(t *testing.T) {
	root := t.TempDir()
	filePath := filepath.Join(root, "not-a-directory")
	if err := os.WriteFile(filePath, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := config.OpenAt(filepath.Join(root, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	service := &AppService{store: store, vault: securestore.New()}
	if err := store.UpsertServer(model.Server{ID: "test-server"}); err != nil { t.Fatal(err) }

	_, err = service.SaveProfile(model.Profile{ServerID: "test-server",
		Name:        "invalid-storage",
		Targets:     []string{model.BackupTargetFiles},
		StoragePath: filePath,
	})
	if err == nil {
		t.Fatal("expected non-directory storage path validation error")
	}
}

func TestSaveProfileRejectsUnknownTarget(t *testing.T) {
	store, err := config.OpenAt(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	service := &AppService{store: store, vault: securestore.New()}
	if err := store.UpsertServer(model.Server{ID: "test-server"}); err != nil { t.Fatal(err) }

	_, err = service.SaveProfile(model.Profile{ServerID: "test-server",Name: "invalid", Targets: []string{"unknown"}})
	if err == nil {
		t.Fatal("expected unknown backup target validation error")
	}
}

func TestSaveProfileRequiresTarget(t *testing.T) {
	store, err := config.OpenAt(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	service := &AppService{store: store, vault: securestore.New()}
	if err := store.UpsertServer(model.Server{ID: "test-server"}); err != nil { t.Fatal(err) }

	_, err = service.SaveProfile(model.Profile{ServerID: "test-server",Name: "empty"})
	if err == nil {
		t.Fatal("expected empty target validation error")
	}
}

func TestGetProfilesProvidesDefaultsForLegacyProfile(t *testing.T) {
	store, err := config.OpenAt(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertProfile(model.Profile{ID: "legacy", Name: "legacy profile"}); err != nil {
		t.Fatal(err)
	}
	service := &AppService{store: store, vault: securestore.New()}
	if err := store.UpsertServer(model.Server{ID: "test-server"}); err != nil { t.Fatal(err) }

	profiles, err := service.GetProfiles()
	if err != nil {
		t.Fatalf("GetProfiles() error = %v", err)
	}
	if len(profiles) != 1 {
		t.Fatalf("GetProfiles() returned %d profiles, want 1", len(profiles))
	}
	if profiles[0].Preset != model.ProfilePresetCustom {
		t.Fatalf("Preset = %q, want %q", profiles[0].Preset, model.ProfilePresetCustom)
	}
	if !reflect.DeepEqual(profiles[0].Targets, []string{model.BackupTargetFiles}) {
		t.Fatalf("Targets = %#v, want files default", profiles[0].Targets)
	}
	if profiles[0].IncludePaths == nil || profiles[0].ExcludePatterns == nil {
		t.Fatal("legacy profile slices must be initialized")
	}
}

func TestGetProfilesConvertsLegacyTargetsToItems(t *testing.T) {
	store, err := config.OpenAt(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertProfile(model.Profile{
		ID:           "legacy-profile",
		Name:         "legacy",
		Targets:      []string{model.BackupTargetDatabases, model.BackupTargetWebServer},
		IncludePaths: []string{"/srv/site"},
	}); err != nil {
		t.Fatal(err)
	}
	service := &AppService{store: store, vault: securestore.New()}
	if err := store.UpsertServer(model.Server{ID: "test-server"}); err != nil { t.Fatal(err) }

	profiles, err := service.GetProfiles()
	if err != nil {
		t.Fatalf("GetProfiles() error = %v", err)
	}
	if len(profiles) != 1 {
		t.Fatalf("profiles count = %d, want 1", len(profiles))
	}
	items := profiles[0].Items
	if len(items) != 4 {
		t.Fatalf("legacy items count = %d, want 4: %#v", len(items), items)
	}
	if items[0].Type != model.BackupItemFiles || items[0].SourcePath != "/srv/site" || items[0].RestorePath != "/srv/site" {
		t.Fatalf("legacy file item was not migrated: %#v", items[0])
	}
	if !hasDatabaseItem(items) || !hasSystemComponent(items, model.SystemComponentCaddy) {
		t.Fatalf("legacy targets were not converted: %#v", items)
	}
}

func TestGetProfileOptionsIncludesOpenGoPanelPreset(t *testing.T) {
	store, err := config.OpenAt(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	service := &AppService{store: store, vault: securestore.New()}
	if err := store.UpsertServer(model.Server{ID: "test-server"}); err != nil { t.Fatal(err) }

	options := service.GetProfileOptions()
	var found bool
	for _, preset := range options.Presets {
		if preset.ID == model.ProfilePresetOpenGoPanel {
			found = true
			if !contains(preset.Targets, model.BackupTargetOpenGoPanel) {
				t.Fatal("Open Go Panel preset does not include the Open Go Panel target")
			}
			if !hasSystemComponent(preset.Items, model.SystemComponentOpenGoPanel) ||
				!hasSystemComponent(preset.Items, model.SystemComponentCaddy) ||
				!hasSystemComponent(preset.Items, model.SystemComponentUsers) ||
				!hasSystemComponent(preset.Items, model.SystemComponentDocker) ||
				!hasDatabaseItem(preset.Items) {
				t.Fatalf("Open Go Panel preset is missing required recovery items: %#v", preset.Items)
			}
			break
		}
	}
	if !found {
		t.Fatal("Open Go Panel preset was not returned")
	}
}

func hasSystemComponent(items []model.BackupItem, component string) bool {
	for _, item := range items {
		if item.Type == model.BackupItemSystem && item.SystemComponent == component {
			return true
		}
	}
	return false
}

func hasDatabaseItem(items []model.BackupItem) bool {
	for _, item := range items {
		if item.Type == model.BackupItemDatabase &&
			item.DatabaseEngine == model.DatabaseEngineAuto &&
			item.DatabaseName == "*" {
			return true
		}
	}
	return false
}

func contains(values []string, value string) bool {
	for _, item := range values {
		if item == value {
			return true
		}
	}
	return false
}

func TestPrepareBackupTasksBuildsOpenGoPanelStreams(t *testing.T) {
	tasks, err := prepareBackupTasks(context.Background(), nil, model.Profile{
		ExcludePatterns: []string{"*.log"},
		Items: []model.BackupItem{{
			ID:              "ogp",
			Name:            "Open Go Panel",
			Type:            model.BackupItemSystem,
			SystemComponent: model.SystemComponentOpenGoPanel,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 2 {
		t.Fatalf("task count = %d, want 2", len(tasks))
	}
	if tasks[0].kind != "system-open-go-panel" || tasks[1].kind != "system-open-go-panel-database" {
		t.Fatalf("unexpected task kinds: %q, %q", tasks[0].kind, tasks[1].kind)
	}
	if tasks[1].sourcePath != "/var/lib/open-go-panel/panel.db" {
		t.Fatalf("SQLite source path = %q", tasks[1].sourcePath)
	}
	if !strings.Contains(tasks[1].command, "c.iterdump()") {
		t.Fatalf("SQLite task is not a streaming logical dump: %s", tasks[1].command)
	}
}

func TestPrepareBackupTasksBuildsSystemComponentStreams(t *testing.T) {
	components := []string{
		model.SystemComponentApplications,
		model.SystemComponentServerFiles,
		model.SystemComponentCaddy,
		model.SystemComponentNginx,
		model.SystemComponentUsers,
		model.SystemComponentSystem,
		model.SystemComponentSystemd,
		model.SystemComponentCron,
		model.SystemComponentDocker,
		model.SystemComponentSSH,
		model.SystemComponentFirewall,
	}
	for _, component := range components {
		t.Run(component, func(t *testing.T) {
			tasks, err := prepareBackupTasks(context.Background(), nil, model.Profile{
				Items: []model.BackupItem{{
					ID:              "component",
					Name:            component,
					Type:            model.BackupItemSystem,
					SystemComponent: component,
				}},
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(tasks) != 1 {
				t.Fatalf("task count = %d, want 1", len(tasks))
			}
			if tasks[0].item.SystemComponent != component || tasks[0].command == "" {
				t.Fatalf("unexpected system task: %#v", tasks[0])
			}
		})
	}
}

func TestProfileServerBinding(t *testing.T) {
	store, err := config.OpenAt(filepath.Join(t.TempDir(), "config.json"))
	if err != nil { t.Fatal(err) }
	s := &AppService{store: store, vault: securestore.New()}
	for _, id := range []string{"a", "b"} {
		if err := store.UpsertServer(model.Server{ID:id}); err != nil { t.Fatal(err) }
	}
	p := model.Profile{Name:"files", StoragePath:t.TempDir(), Items: []model.BackupItem{{Type:model.BackupItemFiles, SourcePath:"/srv"}}}
	if _, err := s.SaveProfile(p); err == nil { t.Fatal("missing server accepted") }
	p.ServerID = "a"
	p, err = s.SaveProfile(p)
	if err != nil { t.Fatal(err) }
	p.ServerID = "b"
	if _, err := s.SaveProfile(p); err == nil { t.Fatal("server reassignment accepted") }
	if err := s.DeleteServer("a"); err == nil { t.Fatal("deleted server referenced by profile") }
}
