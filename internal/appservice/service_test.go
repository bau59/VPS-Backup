package appservice

import (
	"os"
	"path/filepath"
	"reflect"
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

	profile, err := service.SaveProfile(model.Profile{
		Name:            "production",
		Preset:          model.ProfilePresetFullVPS,
		StoragePath:     storageDir,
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

func TestSaveProfileRejectsRelativePaths(t *testing.T) {
	store, err := config.OpenAt(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	service := &AppService{store: store, vault: securestore.New()}

	_, err = service.SaveProfile(model.Profile{
		Name:         "invalid",
		Targets:      []string{model.BackupTargetFiles},
		StoragePath:  t.TempDir(),
		IncludePaths: []string{"relative/path"},
	})
	if err == nil {
		t.Fatal("expected relative path validation error")
	}
}


func TestSaveProfileRequiresStorageDirectory(t *testing.T) {
	store, err := config.OpenAt(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	service := &AppService{store: store, vault: securestore.New()}

	_, err = service.SaveProfile(model.Profile{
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

	_, err = service.SaveProfile(model.Profile{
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

	_, err = service.SaveProfile(model.Profile{Name: "invalid", Targets: []string{"unknown"}})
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

	_, err = service.SaveProfile(model.Profile{Name: "empty"})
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

func TestGetProfileOptionsIncludesOpenGoPanelPreset(t *testing.T) {
	store, err := config.OpenAt(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	service := &AppService{store: store, vault: securestore.New()}

	options := service.GetProfileOptions()
	var found bool
	for _, preset := range options.Presets {
		if preset.ID == model.ProfilePresetOpenGoPanel {
			found = true
			if !contains(preset.Targets, model.BackupTargetOpenGoPanel) {
				t.Fatal("Open Go Panel preset does not include the Open Go Panel target")
			}
			break
		}
	}
	if !found {
		t.Fatal("Open Go Panel preset was not returned")
	}
}

func contains(values []string, value string) bool {
	for _, item := range values {
		if item == value {
			return true
		}
	}
	return false
}
