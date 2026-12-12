package backup

import (
	"os/exec"
	"runtime"
	"strings"
	"testing"
)

func validResticCommandOptions() ResticBackupCommand {
	return ResticBackupCommand{
		BinaryPath:      "/home/backup/.local/share/vps-backup/restic",
		RepositoryURL:   "rest:http://127.0.0.1:12345/",
		PasswordFile:    "/home/backup/.cache/vps-backup/password",
		CacheDirectory:  "/home/backup/.cache/vps-backup/restic",
		Host:            "source-vps",
		Tags:            []string{"profile:profile-id", "item:item-id"},
		ParentSnapshot:  strings.Repeat("a", 64),
		ExcludePatterns: []string{"*.log", "cache/"},
		SourcePaths:     []string{"/home/site with spaces"},
	}
}

func TestBuildResticBackupCommand(t *testing.T) {
	command, err := BuildResticBackupCommand(validResticCommandOptions())
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{
		"RESTIC_REPOSITORY='rest:http://127.0.0.1:12345/'",
		"RESTIC_PASSWORD_FILE='/home/backup/.cache/vps-backup/password'",
		"--retry-lock' '30m' 'backup' '--json'",
		"trap ",
		"EXIT; trap 'exit 129' HUP",
		"'--parent' '" + strings.Repeat("a", 64) + "'",
		"'--exclude' '*.log'",
		"'--exclude' 'cache/'",
		"'--' '/home/site with spaces'",
	} {
		if !strings.Contains(command, expected) {
			t.Fatalf("Restic command does not contain %q: %s", expected, command)
		}
	}
	if strings.Contains(command, "exec ") {
		t.Fatalf("Restic command must leave the shell active for its cleanup trap: %s", command)
	}
	if runtime.GOOS != "windows" {
		process := exec.Command("sh", "-n")
		process.Stdin = strings.NewReader(command)
		if output, err := process.CombinedOutput(); err != nil {
			t.Fatalf("Restic command has invalid shell syntax: %v: %s\n%s", err, output, command)
		}
	}
}

func TestBuildResticBackupCommandExpandsOptionalSystemPaths(t *testing.T) {
	options := validResticCommandOptions()
	options.ExpandGlobs = true
	options.RequiresRoot = true
	options.SourcePaths = []string{
		"/etc/caddy",
		"/etc/php/*/fpm/conf.d/*ioncube*.ini",
	}
	command, err := BuildResticBackupCommand(options)
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{
		"if [ \"$(id -u)\" -ne 0 ]",
		"for pattern in '/etc/caddy' '/etc/php/*/fpm/conf.d/*ioncube*.ini'",
		"for candidate in $pattern",
		"set -- \"$@\" \"$candidate\"",
		"none of the selected component paths exists",
		"\"$@\"",
	} {
		if !strings.Contains(command, expected) {
			t.Fatalf("system Restic command does not contain %q: %s", expected, command)
		}
	}
	if runtime.GOOS != "windows" {
		process := exec.Command("sh", "-n")
		process.Stdin = strings.NewReader(command)
		if output, err := process.CombinedOutput(); err != nil {
			t.Fatalf("system Restic command has invalid shell syntax: %v: %s\n%s", err, output, command)
		}
	}
}

func TestBuildResticBackupCommandRejectsUnsafeRepositoryAndPaths(t *testing.T) {
	options := validResticCommandOptions()
	options.RepositoryURL = "rest:http://0.0.0.0:12345/"
	if _, err := BuildResticBackupCommand(options); err == nil {
		t.Fatal("expected non-loopback repository URL to be rejected")
	}
	options = validResticCommandOptions()
	options.SourcePaths = []string{"/home/site; touch /tmp/pwned"}
	if _, err := BuildResticBackupCommand(options); err == nil {
		t.Fatal("expected shell metacharacters in source path to be rejected")
	}
	options = validResticCommandOptions()
	options.ParentSnapshot = "--help"
	if _, err := BuildResticBackupCommand(options); err == nil {
		t.Fatal("expected invalid parent snapshot ID to be rejected")
	}
}
