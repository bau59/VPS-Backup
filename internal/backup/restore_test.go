package backup

import (
	"os/exec"
	"runtime"
	"strings"
	"testing"

	"github.com/bau59/vps-backup/internal/model"
)

func TestBuildResticFileRestoreCommand(t *testing.T) {
	directoryCommand, err := BuildResticFileRestoreCommand("/home/bau/apps/site", "/restore/site", true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(directoryCommand, "--strip-components=4") {
		t.Fatalf("directory restore command does not strip the source path prefix: %s", directoryCommand)
	}
	fileCommand, err := BuildResticFileRestoreCommand("/etc/caddy/Caddyfile", "/restore/Caddyfile", false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(fileCommand, "--strip-components=2") || !strings.Contains(fileCommand, "Caddyfile") {
		t.Fatalf("file restore command does not select the original file: %s", fileCommand)
	}
}

func TestBuildFileRestoreCommand(t *testing.T) {
	directoryCommand, err := BuildFileRestoreCommand("/srv/app", "/var/www/app", true)
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{
		"system component operation requires root SSH access",
		"mkdir -p -- '/var/www'",
		"mktemp -d",
		"tar --extract --file=- --directory=\"$tmp\"",
		"pre-restore",
	} {
		if !strings.Contains(directoryCommand, expected) {
			t.Fatalf("directory restore command %q does not contain %q", directoryCommand, expected)
		}
	}

	fileCommand, err := BuildFileRestoreCommand("/srv/source's file.txt", "/var/www/target's file.txt", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{
		"mktemp -d",
		"source",
		"pre-restore",
		"mv --",
	} {
		if !strings.Contains(fileCommand, expected) {
			t.Fatalf("file restore command %q does not contain %q", fileCommand, expected)
		}
	}
	if strings.Contains(fileCommand, "\"$tmp/source's file.txt\"") {
		t.Fatalf("file restore command contains unquoted source filename: %s", fileCommand)
	}
}

func TestBuildFileRestoreCommandRejectsUnsafeDestination(t *testing.T) {
	if _, err := BuildFileRestoreCommand("/srv/app", "/", true); err == nil {
		t.Fatal("expected filesystem root destination to be rejected")
	}
	if _, err := BuildFileRestoreCommand("relative", "/var/www/app", true); err == nil {
		t.Fatal("expected relative source path to be rejected")
	}
}

func TestBuildDatabaseRestoreCommand(t *testing.T) {
	mysqlName := "production" + string(rune(96)) + "db"
	mysql, err := BuildDatabaseRestoreCommand(model.DatabaseEngineMySQL, mysqlName)
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"DROP DATABASE IF EXISTS", "CREATE DATABASE", "mysql", "--database="} {
		if !strings.Contains(mysql, expected) {
			t.Fatalf("MySQL restore command %q does not contain %q", mysql, expected)
		}
	}
	if !strings.Contains(mysql, "production"+string(rune(96))+string(rune(96))+"db") {
		t.Fatalf("MySQL identifier was not escaped: %s", mysql)
	}

	postgres, err := BuildDatabaseRestoreCommand(model.DatabaseEnginePostgreSQL, "production db")
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"dropdb --if-exists", "createdb --", "pg_restore --no-owner --no-acl", "production db"} {
		if !strings.Contains(postgres, expected) {
			t.Fatalf("PostgreSQL restore command %q does not contain %q", postgres, expected)
		}
	}
}

func TestBuildSQLiteRestoreCommandStreamsIntoReplacementDatabase(t *testing.T) {
	command, err := BuildSQLiteRestoreCommand("/var/lib/open-go-panel/panel.db")
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{
		"systemctl stop open-go-panel",
		"python3 -c",
		"sqlite3.complete_statement",
		"panel.db.restore",
		"pre-restore",
		"systemctl start open-go-panel.service",
	} {
		if !strings.Contains(command, expected) {
			t.Fatalf("SQLite restore command %q does not contain %q", command, expected)
		}
	}
}

func TestBuildSystemArchiveRestoreCommand(t *testing.T) {
	generic := BuildSystemArchiveRestoreCommand("system-caddy")
	if !strings.Contains(generic, "tar --extract --file=- --directory=/") {
		t.Fatalf("generic system restore command is invalid: %s", generic)
	}
	docker := BuildSystemArchiveRestoreCommand("system-docker")
	if !strings.Contains(docker, "systemctl stop docker.service") ||
		!strings.Contains(docker, "systemctl start containerd.service docker.service") {
		t.Fatalf("Docker restore command does not bracket volume extraction: %s", docker)
	}
	systemd := BuildSystemArchiveRestoreCommand("system-systemd")
	if !strings.Contains(systemd, "systemctl daemon-reload") {
		t.Fatalf("systemd restore command does not reload unit definitions: %s", systemd)
	}
}

func TestBuildRestoreCommandDispatch(t *testing.T) {
	command, err := BuildRestoreCommand(model.BackupManifestItem{
		Type: model.BackupItemSystem,
		Kind: "system-open-go-panel-database",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(command, "panel.db.restore") {
		t.Fatalf("Open Go Panel database restore command is invalid: %s", command)
	}

	mysqlGlobals, err := BuildRestoreCommand(model.BackupManifestItem{
		Type:           model.BackupItemDatabase,
		Kind:           "database-globals",
		DatabaseEngine: model.DatabaseEngineMySQL,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(mysqlGlobals, "exec \"$client\"") {
		t.Fatalf("MySQL globals restore command is invalid: %s", mysqlGlobals)
	}
}

func TestRestoreCommandsHaveValidShellSyntax(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sh syntax validation is not available on Windows")
	}
	fileDirectory, err := BuildFileRestoreCommand("/srv/app", "/var/www/app", true)
	if err != nil {
		t.Fatal(err)
	}
	fileSingle, err := BuildFileRestoreCommand("/srv/source's file.txt", "/var/www/target's file.txt", false)
	if err != nil {
		t.Fatal(err)
	}
	mysql, err := BuildDatabaseRestoreCommand(model.DatabaseEngineMySQL, "production`db")
	if err != nil {
		t.Fatal(err)
	}
	postgres, err := BuildDatabaseRestoreCommand(model.DatabaseEnginePostgreSQL, "production db")
	if err != nil {
		t.Fatal(err)
	}
	sqlite, err := BuildSQLiteRestoreCommand("/var/lib/open-go-panel/panel.db")
	if err != nil {
		t.Fatal(err)
	}

	resticDirectory, resticErr := BuildResticFileRestoreCommand("/srv/app", "/var/www/app", true)
	if resticErr != nil {
		t.Fatal(resticErr)
	}
	commands := []string{
		fileDirectory,
		resticDirectory,
		fileSingle,
		mysql,
		postgres,
		BuildMySQLGlobalsRestoreCommand(),
		BuildPostgreSQLGlobalsRestoreCommand(),
		BuildMySQLGlobalsCommand(),
		sqlite,
		BuildOpenGoPanelFilesRestoreCommand(),
		BuildApplicationsRestoreCommand(),
	}
	for i, command := range commands {
		process := exec.Command("sh", "-n")
		process.Stdin = strings.NewReader(command)
		if output, err := process.CombinedOutput(); err != nil {
			t.Fatalf("restore command %d has invalid shell syntax: %v: %s\n%s", i, err, output, command)
		}
	}
}


func TestBuildOpenGoPanelFilesRestoreCommandIsSelective(t *testing.T) {
	command := BuildOpenGoPanelFilesRestoreCommand()
	for _, expected := range []string{
		"--directory=\"$tmp\"",
		"etc/open-go-panel",
		"var/lib/open-go-panel/apps.json",
		"var/lib/open-go-panel/databases.json",
		"var/lib/open-go-panel/caddy-sites.json",
		"var/lib/open-go-panel/runners",
		"var/lib/open-go-panel/env",
		".pre-restore.",
		"restore_old",
	} {
		if !strings.Contains(command, expected) {
			t.Fatalf("Open Go Panel restore command %q does not contain %q", command, expected)
		}
	}
	for _, forbidden := range []string{
		"--directory=/",
		"/etc/systemd",
		"/etc/php",
		"/etc/ssh",
		"/etc/ufw",
		"/usr/local/bin/open-go-panel",
		"/usr/local/lib/open-go-panel/ioncube",
	} {
		if strings.Contains(command, forbidden) {
			t.Fatalf("Open Go Panel restore command unexpectedly includes %q", forbidden)
		}
	}
}

func TestBuildRestoreCommandRejectsUnrelatedSystemComponents(t *testing.T) {
	for _, kind := range []string{"system-ssh", "system-firewall", "system-caddy", "system-docker", "system-os-config"} {
		if _, err := BuildRestoreCommand(model.BackupManifestItem{Type: model.BackupItemSystem, Kind: kind}); err == nil {
			t.Fatalf("expected %q to be excluded from Open Go Panel migration", kind)
		}
	}
}


func TestBuildApplicationsRestoreCommandKeepsPreviousFiles(t *testing.T) {
	command := BuildApplicationsRestoreCommand()
	for _, expected := range []string{
		"tar --extract --file=- --directory=/",
		"--numeric-owner",
		"--acls",
		"--xattrs",
		"--backup=numbered",
	} {
		if !strings.Contains(command, expected) {
			t.Fatalf("applications restore command %q does not contain %q", command, expected)
		}
	}
}
