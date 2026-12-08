package appservice

import (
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
	store, err := config.OpenAt(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	service := &AppService{store: store, vault: securestore.New()}

	profile, err := service.SaveProfile(model.Profile{
		Name:            "production",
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
}

func TestSaveProfileRejectsRelativePaths(t *testing.T) {
	store, err := config.OpenAt(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	service := &AppService{store: store, vault: securestore.New()}

	_, err = service.SaveProfile(model.Profile{
		Name:         "invalid",
		IncludePaths: []string{"relative/path"},
	})
	if err == nil {
		t.Fatal("expected relative path validation error")
	}
}
