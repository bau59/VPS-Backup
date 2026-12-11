package backup

import (
	"fmt"
	"path"
	"strconv"
	"strings"

	"github.com/bau59/vps-backup/internal/model"
)

func BuildRestoreCommand(item model.BackupManifestItem) (string, error) {
	switch item.Type {
	case model.BackupItemFiles:
		if item.SourceFormat == "restic-filesystem" {
			return BuildResticFileRestoreCommand(item.SourcePath, item.RestorePath, item.SourceIsDir)
		}
		return BuildFileRestoreCommand(item.SourcePath, item.RestorePath, item.SourceIsDir)

	case model.BackupItemDatabase:
		if item.Kind == "database-globals" {
			switch item.DatabaseEngine {
			case model.DatabaseEngineMySQL, model.DatabaseEngineMariaDB:
				return BuildMySQLGlobalsRestoreCommand(), nil
			case model.DatabaseEnginePostgreSQL:
				return BuildPostgreSQLGlobalsRestoreCommand(), nil
			default:
				return "", fmt.Errorf("unsupported database globals engine %q", item.DatabaseEngine)
			}
		}
		return BuildDatabaseRestoreCommand(item.DatabaseEngine, item.RestoreDatabaseName)

	case model.BackupItemSystem:
		switch item.Kind {
		case "system-open-go-panel":
			return BuildOpenGoPanelFilesRestoreCommand(), nil
		case "system-open-go-panel-database":
			return BuildSQLiteRestoreCommand("/var/lib/open-go-panel/panel.db")
		case "system-applications":
			return BuildApplicationsRestoreCommand(), nil
		default:
			return "", fmt.Errorf("system component %q is not supported by Open Go Panel migration", item.Kind)
		}

	default:
		return "", fmt.Errorf("unsupported restore item type %q", item.Type)
	}
}


func BuildResticFileRestoreCommand(sourcePath, restorePath string, sourceIsDir bool) (string, error) {
	sourcePath, err := validateAbsoluteRestorePath(sourcePath)
	if err != nil {
		return "", fmt.Errorf("source path: %w", err)
	}
	restorePath, err = validateAbsoluteRestorePath(restorePath)
	if err != nil {
		return "", fmt.Errorf("restore path: %w", err)
	}
	if restorePath == "/" {
		return "", fmt.Errorf("file restore destination cannot be the filesystem root")
	}

	trimmedSource := strings.TrimPrefix(sourcePath, "/")
	stripComponents := len(strings.Split(trimmedSource, "/"))
	if !sourceIsDir {
		stripComponents--
	}
	if stripComponents < 0 {
		stripComponents = 0
	}
	parent := path.Dir(restorePath)
	tempPattern := path.Join(parent, ".vps-backup-restore.XXXXXX")
	var command strings.Builder
	command.WriteString(requireRoot("mkdir -p -- " + shellQuote(parent) + " || exit 1; "))
	command.WriteString("tmp=$(mktemp -d " + shellQuote(tempPattern) + ") || exit 1; ")
	command.WriteString("if ! tar --extract --file=- --directory=\"$tmp\" --strip-components=" + strconv.Itoa(stripComponents) + " --numeric-owner --same-owner --same-permissions --acls --xattrs; then rm -rf -- \"$tmp\"; exit 1; fi; ")
	command.WriteString("backup=" + shellQuote(restorePath+".pre-restore.") + "$(date +%s).$; ")
	command.WriteString("if [ -e " + shellQuote(restorePath) + " ] || [ -L " + shellQuote(restorePath) + " ]; then mv -- " + shellQuote(restorePath) + " \"$backup\" || { rm -rf -- \"$tmp\"; exit 1; }; fi; ")
	if sourceIsDir {
		command.WriteString("if ! mv -- \"$tmp\" " + shellQuote(restorePath) + "; then ")
	} else {
		sourceFile := "\"$tmp/\"" + shellQuote(path.Base(sourcePath))
		command.WriteString("if [ ! -e " + sourceFile + " ] && [ ! -L " + sourceFile + " ]; then echo 'restored archive does not contain expected file' >&2; rm -rf -- \"$tmp\"; exit 1; fi; ")
		command.WriteString("if ! mv -- " + sourceFile + " " + shellQuote(restorePath) + "; then ")
	}
	command.WriteString("if [ -e \"$backup\" ] || [ -L \"$backup\" ]; then mv -- \"$backup\" " + shellQuote(restorePath) + "; fi; ")
	command.WriteString("rm -rf -- \"$tmp\"; exit 1; fi; rm -rf -- \"$tmp\"")
	return command.String(), nil
}

func BuildFileRestoreCommand(sourcePath, restorePath string, sourceIsDir bool) (string, error) {
	sourcePath, err := validateAbsoluteRestorePath(sourcePath)
	if err != nil {
		return "", fmt.Errorf("source path: %w", err)
	}
	restorePath, err = validateAbsoluteRestorePath(restorePath)
	if err != nil {
		return "", fmt.Errorf("restore path: %w", err)
	}
	if restorePath == "/" {
		return "", fmt.Errorf("file restore destination cannot be the filesystem root")
	}

	if sourceIsDir {
		parent := path.Dir(restorePath)
		tempPattern := path.Join(parent, ".vps-backup-restore.XXXXXX")
		var command strings.Builder
		command.WriteString(requireRoot("mkdir -p -- " + shellQuote(parent) + " || exit 1; "))
		command.WriteString("tmp=$(mktemp -d " + shellQuote(tempPattern) + ") || exit 1; ")
		command.WriteString("if ! tar --extract --file=- --directory=\"$tmp\" --numeric-owner --same-owner --same-permissions --acls --xattrs; then rm -rf -- \"$tmp\"; exit 1; fi; ")
		command.WriteString("backup=" + shellQuote(restorePath+".pre-restore.") + "$(date +%s).$$; ")
		command.WriteString("if [ -e " + shellQuote(restorePath) + " ] || [ -L " + shellQuote(restorePath) + " ]; then mv -- " + shellQuote(restorePath) + " \"$backup\" || { rm -rf -- \"$tmp\"; exit 1; }; fi; ")
		command.WriteString("if ! mv -- \"$tmp\" " + shellQuote(restorePath) + "; then ")
		command.WriteString("if [ -e \"$backup\" ] || [ -L \"$backup\" ]; then mv -- \"$backup\" " + shellQuote(restorePath) + "; fi; ")
		command.WriteString("rm -rf -- \"$tmp\"; exit 1; fi")
		return command.String(), nil
	}

	parent := path.Dir(restorePath)
	sourceName := path.Base(sourcePath)
	tempPattern := path.Join(parent, ".vps-backup-restore.XXXXXX")
	var command strings.Builder
	command.WriteString(requireRoot("mkdir -p -- " + shellQuote(parent) + " || exit 1; "))
	command.WriteString("tmp=$(mktemp -d " + shellQuote(tempPattern) + ") || exit 1; ")
	command.WriteString("if ! tar --extract --file=- --directory=\"$tmp\" --numeric-owner --same-owner --same-permissions --acls --xattrs; then rm -rf -- \"$tmp\"; exit 1; fi; ")
	sourceFile := "\"$tmp/\"" + shellQuote(sourceName)
	command.WriteString("if [ ! -e " + sourceFile + " ] && [ ! -L " + sourceFile + " ]; then echo 'restored archive does not contain expected file' >&2; rm -rf -- \"$tmp\"; exit 1; fi; ")
	command.WriteString("backup=" + shellQuote(restorePath+".pre-restore.") + "$(date +%s).$$; ")
	command.WriteString("if [ -e " + shellQuote(restorePath) + " ] || [ -L " + shellQuote(restorePath) + " ]; then mv -- " + shellQuote(restorePath) + " \"$backup\" || { rm -rf -- \"$tmp\"; exit 1; }; fi; ")
	command.WriteString("if ! mv -- " + sourceFile + " " + shellQuote(restorePath) + "; then ")
	command.WriteString("if [ -e \"$backup\" ] || [ -L \"$backup\" ]; then mv -- \"$backup\" " + shellQuote(restorePath) + "; fi; ")
	command.WriteString("rm -rf -- \"$tmp\"; exit 1; fi; rm -rf -- \"$tmp\"")
	return command.String(), nil
}

func BuildDatabaseRestoreCommand(engine, databaseName string) (string, error) {
	databaseName = strings.TrimSpace(databaseName)
	if databaseName == "" || strings.ContainsAny(databaseName, string([]byte{0, 10, 13})) {
		return "", fmt.Errorf("restore database name is required")
	}

	switch engine {
	case model.DatabaseEngineMySQL, model.DatabaseEngineMariaDB:
		identifier := "\x60" + strings.ReplaceAll(databaseName, "\x60", "\x60\x60") + "\x60"
		createSQL := "DROP DATABASE IF EXISTS " + identifier + "; CREATE DATABASE " + identifier
		return "if command -v mariadb >/dev/null 2>&1; then client=mariadb; " +
			"elif command -v mysql >/dev/null 2>&1; then client=mysql; " +
			"else echo 'mysql or mariadb client is required' >&2; exit 127; fi; " +
			"\"$client\" -e " + shellQuote(createSQL) + " </dev/null && exec \"$client\" --database=" + shellQuote(databaseName), nil

	case model.DatabaseEnginePostgreSQL:
		command := "dropdb --if-exists -- " + shellQuote(databaseName) +
			" && createdb -- " + shellQuote(databaseName) +
			" && exec pg_restore --no-owner --no-acl --dbname=" + shellQuote(databaseName)
		return postgresUserCommand(command, "pg_restore", false), nil

	default:
		return "", fmt.Errorf("unsupported database engine %q", engine)
	}
}

func BuildMySQLGlobalsRestoreCommand() string {
	return "if command -v mariadb >/dev/null 2>&1; then client=mariadb; " +
		"elif command -v mysql >/dev/null 2>&1; then client=mysql; " +
		"else echo 'mysql or mariadb client is required' >&2; exit 127; fi; exec \"$client\""
}

func BuildPostgreSQLGlobalsRestoreCommand() string {
	return postgresUserCommand("psql -X", "psql", false)
}

func BuildSQLiteRestoreCommand(databasePath string) (string, error) {
	databasePath, err := validateAbsoluteRestorePath(databasePath)
	if err != nil {
		return "", err
	}
	tempPath := databasePath + ".restore"
	script := "import os,sqlite3,sys; p=" + strconv.Quote(tempPath) + "; c=sqlite3.connect(p); b='';\n" +
		"for line in sys.stdin:\n b+=line\n if sqlite3.complete_statement(b):\n  c.execute(b); b=''\n" +
		"if b.strip(): raise RuntimeError('incomplete SQL statement in restore stream')\n" +
		"c.commit(); c.close(); os.chmod(p,0o600)"
	var command strings.Builder
	command.WriteString(requireRoot(
		"if [ ! -d " + shellQuote(path.Dir(databasePath)) + " ]; then echo 'Open Go Panel data directory is missing' >&2; exit 1; fi; ",
	))
	command.WriteString("systemctl stop open-go-panel-mcp.service open-go-panel.service >/dev/null 2>&1 || true; ")
	command.WriteString("rm -f -- " + shellQuote(tempPath) + "; ")
	command.WriteString("if ! python3 -c " + shellQuote(script) + "; then rm -f -- " + shellQuote(tempPath) + "; systemctl start open-go-panel.service >/dev/null 2>&1 || true; systemctl start open-go-panel-mcp.service >/dev/null 2>&1 || true; exit 1; fi; ")
	command.WriteString("stamp=$(date +%s).$$; ")
	command.WriteString("restore_old() { for suffix in '' '-wal' '-shm'; do old=" + shellQuote(databasePath+".pre-restore.") + "$stamp$suffix; if [ -e \"$old\" ] || [ -L \"$old\" ]; then mv -- \"$old\" " + shellQuote(databasePath) + "$suffix || return 1; fi; done; }; ")
	command.WriteString("for suffix in '' '-wal' '-shm'; do if [ -e " + shellQuote(databasePath) + "$suffix ] || [ -L " + shellQuote(databasePath) + "$suffix ]; then ")
	command.WriteString("if ! mv -- " + shellQuote(databasePath) + "$suffix " + shellQuote(databasePath+".pre-restore.") + "$stamp$suffix; then restore_old; systemctl start open-go-panel.service >/dev/null 2>&1 || true; exit 1; fi; fi; done; ")
	command.WriteString("if ! mv -- " + shellQuote(tempPath) + " " + shellQuote(databasePath) + "; then restore_old; systemctl start open-go-panel.service >/dev/null 2>&1 || true; exit 1; fi; ")
	command.WriteString("oldDb=" + shellQuote(databasePath+".pre-restore.") + "$stamp; if [ -e \"$oldDb\" ]; then ")
	command.WriteString("if ! chown --reference=\"$oldDb\" " + shellQuote(databasePath) + " || ! chmod --reference=\"$oldDb\" " + shellQuote(databasePath) + "; then rm -f -- " + shellQuote(databasePath) + "; restore_old; systemctl start open-go-panel.service >/dev/null 2>&1 || true; exit 1; fi; fi; ")
	command.WriteString("if ! systemctl start open-go-panel.service; then rm -f -- " + shellQuote(databasePath) + " " + shellQuote(databasePath+"-wal") + " " + shellQuote(databasePath+"-shm") + "; ")
	command.WriteString("restore_old; systemctl start open-go-panel.service >/dev/null 2>&1 || true; exit 1; fi; ")
	command.WriteString("systemctl start open-go-panel-mcp.service >/dev/null 2>&1 || true")
	return command.String(), nil
}

func BuildSystemArchiveRestoreCommand(kind string) string {
	extract := "tar --extract --file=- --directory=/ --numeric-owner --same-owner --same-permissions --acls --xattrs"
	switch kind {
	case "system-docker":
		return requireRoot(
			"systemctl stop docker.service containerd.service >/dev/null 2>&1 || true; " +
				"if " + extract + "; then systemctl start containerd.service docker.service >/dev/null 2>&1 || true; " +
				"else status=$?; systemctl start containerd.service docker.service >/dev/null 2>&1 || true; exit \"$status\"; fi",
		)
	case "system-systemd":
		return requireRoot(extract + " && systemctl daemon-reload")
	default:
		return requireRoot("exec " + extract)
	}
}

func validateAbsoluteRestorePath(value string) (string, error) {
	value = path.Clean(strings.TrimSpace(value))
	if !path.IsAbs(value) || strings.ContainsAny(value, string([]byte{0, 10, 13})) {
		return "", fmt.Errorf("path must be absolute")
	}
	return value, nil
}


func BuildOpenGoPanelFilesRestoreCommand() string {
	paths := []string{
		"etc/open-go-panel",
		"var/lib/open-go-panel/apps.json",
		"var/lib/open-go-panel/databases.json",
		"var/lib/open-go-panel/caddy-sites.json",
		"var/lib/open-go-panel/runners",
		"var/lib/open-go-panel/env",
	}
	var command strings.Builder
	command.WriteString(requireRoot(
		"set -eu; " +
			"tmp=$(mktemp -d /var/tmp/vps-backup-ogp.XXXXXX) || exit 1; " +
			"backup=$(mktemp -d /var/lib/open-go-panel/.pre-restore.XXXXXX) || { rm -rf -- \"$tmp\"; exit 1; }; ",
	))
	command.WriteString("cleanup_tmp() { rm -rf -- \"$tmp\"; }; ")
	command.WriteString("restore_old() { for rel in \"$@\"; do dest=\"/$rel\"; saved=\"$backup/$rel\"; rm -rf -- \"$dest\"; if [ -e \"$saved\" ] || [ -L \"$saved\" ]; then mkdir -p -- \"$(dirname \"$dest\")\"; mv -- \"$saved\" \"$dest\" || return 1; fi; done; }; ")
	command.WriteString("tar --extract --file=- --directory=\"$tmp\" --numeric-owner --same-owner --same-permissions --acls --xattrs || { cleanup_tmp; rm -rf -- \"$backup\"; exit 1; }; ")
	command.WriteString("changed=''; ")
	for _, rel := range paths {
		command.WriteString("src=\"$tmp/"+rel+"\"; dest=\"/"+rel+"\"; saved=\"$backup/"+rel+"\"; ")
		command.WriteString("if [ -e \"$src\" ] || [ -L \"$src\" ]; then ")
		command.WriteString("mkdir -p -- \"$(dirname \"$dest\")\" \"$(dirname \"$saved\")\"; ")
		command.WriteString("if [ -e \"$dest\" ] || [ -L \"$dest\" ]; then mv -- \"$dest\" \"$saved\" || { restore_old $changed; cleanup_tmp; rm -rf -- \"$backup\"; exit 1; }; fi; ")
		command.WriteString("changed=\"$changed "+rel+"\"; ")
		command.WriteString("if ! mv -- \"$src\" \"$dest\"; then restore_old $changed; cleanup_tmp; rm -rf -- \"$backup\"; exit 1; fi; fi; ")
	}
	command.WriteString("cleanup_tmp; if [ -z \"$changed\" ]; then rmdir -- \"$backup\"; else if ! systemctl restart open-go-panel.service >/dev/null 2>&1; then if restore_old $changed; then rm -rf -- \"$backup\"; systemctl restart open-go-panel.service >/dev/null 2>&1 || true; else printf 'Open Go Panel rollback is incomplete; previous settings remain in %s\\n' \"$backup\" >&2; fi; exit 1; fi; printf 'Previous Open Go Panel settings saved in %s\\n' \"$backup\"; fi")
	return command.String()
}


func BuildApplicationsRestoreCommand() string {
	return requireRoot("exec tar --extract --file=- --directory=/ --numeric-owner --same-owner --same-permissions --acls --xattrs --backup=numbered")
}
