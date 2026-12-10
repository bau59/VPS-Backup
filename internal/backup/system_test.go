package backup

import (
	"strings"
	"testing"

	"github.com/bau59/vps-backup/internal/model"
)

func TestBuildSystemComponentStreams(t *testing.T) {
	components := []string{
		model.SystemComponentOpenGoPanel,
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
			streams, err := BuildSystemComponentStreams(component, []string{"*.log", "cache/"})
			if err != nil {
				t.Fatal(err)
			}
			if len(streams) == 0 {
				t.Fatal("expected at least one stream")
			}
			for _, stream := range streams {
				if stream.Name == "" || stream.Filename == "" || stream.Kind == "" || stream.Command == "" {
					t.Fatalf("incomplete system stream: %#v", stream)
				}
				if !strings.Contains(stream.Command, "system component operation requires root SSH access") {
					t.Fatalf("system stream has no root guard: %s", stream.Command)
				}
			}
		})
	}
}

func TestOpenGoPanelStreamsIncludeConsistentSQLiteDump(t *testing.T) {
	streams, err := BuildSystemComponentStreams(model.SystemComponentOpenGoPanel, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(streams) != 2 {
		t.Fatalf("Open Go Panel stream count = %d, want 2", len(streams))
	}
	database := streams[1]
	if database.SourcePath != "/var/lib/open-go-panel/panel.db" {
		t.Fatalf("SQLite source path = %q", database.SourcePath)
	}
	for _, expected := range []string{
		"python3 -c",
		"mode=ro",
		"c.execute(",
		"BEGIN",
		"c.iterdump()",
		"INSERT INTO \"mcp_connections\"",
		"sys.stdout.writelines",
	} {
		if !strings.Contains(database.Command, expected) {
			t.Fatalf("SQLite dump command %q does not contain %q", database.Command, expected)
		}
	}
}

func TestBuildSystemTarCommandUsesExpandedPaths(t *testing.T) {
	command, err := buildSystemTarCommand(
		[]string{"/etc/caddy", "/etc/systemd/system/open-go-panel-app-*.service"},
		[]string{"*.log"},
		true,
	)
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{
		"for path in etc/caddy etc/systemd/system/open-go-panel-app-*.service",
		"set -- \"$@\" \"$path\"",
		"--exclude=*.log",
		"\"$@\"",
	} {
		if !strings.Contains(command, expected) {
			t.Fatalf("system tar command %q does not contain %q", command, expected)
		}
	}
	if strings.Contains(command, "'$@'") {
		t.Fatalf("system tar command quotes positional parameters literally: %s", command)
	}
}

func TestBuildSQLiteDumpCommandRejectsRelativePath(t *testing.T) {
	if _, err := BuildSQLiteDumpCommand("var/lib/panel.db"); err == nil {
		t.Fatal("expected absolute path validation error")
	}
}

func TestSystemStreamsExposeResticSourcePathsAndExcludes(t *testing.T) {
	caddy, err := BuildSystemComponentStreams(model.SystemComponentCaddy, []string{"*.log"})
	if err != nil {
		t.Fatal(err)
	}
	if len(caddy) != 1 || len(caddy[0].SourcePaths) != 2 || !caddy[0].RequiresRoot {
		t.Fatalf("unexpected Caddy source definition: %#v", caddy)
	}
	if len(caddy[0].ExcludePatterns) != 1 || caddy[0].ExcludePatterns[0] != "*.log" {
		t.Fatalf("user exclude patterns were not preserved: %#v", caddy[0].ExcludePatterns)
	}

	server, err := BuildSystemComponentStreams(model.SystemComponentServerFiles, []string{"*.log"})
	if err != nil {
		t.Fatal(err)
	}
	if len(server) != 1 || len(server[0].SourcePaths) != 1 || server[0].SourcePaths[0] != "/" {
		t.Fatalf("unexpected full-server source definition: %#v", server)
	}
	if server[0].ExcludePatterns[0] != "*.log" {
		t.Fatalf("full-server source changed the user exclude pattern: %#v", server[0].ExcludePatterns)
	}
	if !containsPattern(server[0].ExcludePatterns, "/proc") || !containsPattern(server[0].ExcludePatterns, "/var/lib/mysql") {
		t.Fatalf("full-server system exclusions are missing: %#v", server[0].ExcludePatterns)
	}
}

func containsPattern(patterns []string, expected string) bool {
	for _, pattern := range patterns {
		if pattern == expected {
			return true
		}
	}
	return false
}

func TestBuildSystemComponentStreamsRejectsUnknownComponent(t *testing.T) {
	if _, err := BuildSystemComponentStreams("unknown", nil); err == nil {
		t.Fatal("expected unsupported component error")
	}
}

func TestOpenGoPanelComponentIsOptionalOnlyWhenDetectedByCaller(t *testing.T) {
	streams, err := BuildSystemComponentStreams(model.SystemComponentOpenGoPanel, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, stream := range streams {
		if !stream.Optional || stream.PresenceCommand == "" {
			t.Fatalf("Open Go Panel stream must expose optional presence check: %#v", stream)
		}
	}
	if !strings.Contains(streams[0].PresenceCommand, "/var/lib/open-go-panel/panel.db") {
		t.Fatalf("presence check does not target panel state database: %s", streams[0].PresenceCommand)
	}
}

func TestBuildSystemComponentPresenceCommandRequiresAbsolutePath(t *testing.T) {
	if _, err := BuildSystemComponentPresenceCommand("var/lib/panel.db"); err == nil {
		t.Fatal("expected absolute path validation error")
	}
}

func TestBuildSystemComponentCheckCommand(t *testing.T) {
	command, err := BuildSystemComponentCheckCommand(model.SystemComponentCaddy)
	if err != nil { t.Fatal(err) }
	for _, expected := range []string{"id -u", "/etc/caddy", "/var/lib/caddy", "missing"} {
		if !strings.Contains(command, expected) { t.Fatalf("component check command missing %q: %s", expected, command) }
	}
	if _, err := BuildSystemComponentCheckCommand("unknown"); err == nil { t.Fatal("expected unknown component rejection") }
}

func TestBuildSystemComponentSizeCommand(t *testing.T) {
	command, err := BuildSystemComponentSizeCommand(model.SystemComponentCaddy)
	if err != nil { t.Fatal(err) }
	for _, expected := range []string{"id -u", "du -sb", "/etc/caddy", "/var/lib/caddy"} {
		if !strings.Contains(command, expected) { t.Fatalf("system size command missing %q: %s", expected, command) }
	}
}
