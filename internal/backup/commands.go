package backup

import (
	"fmt"
	"path"
	"strings"

	"github.com/bau59/vps-backup/internal/model"
)

const noDatabaseClient = "__VPS_BACKUP_NO_DATABASE_CLIENT__"

func BuildTarCommand(sourcePath string, excludes []string) (string, error) {
	sourcePath = path.Clean(strings.TrimSpace(sourcePath))
	if !path.IsAbs(sourcePath) {
		return "", fmt.Errorf("source path must be absolute")
	}

	args := []string{
		"tar",
		"--create",
		"--file=-",
		"--numeric-owner",
		"--acls",
		"--xattrs",
	}
	if sourcePath == "/" {
		for _, item := range []string{"proc", "sys", "dev", "run", "tmp", "var/tmp", "mnt", "media"} {
			args = append(args,
				"--exclude=./"+item,
				"--exclude=./"+item+"/**",
			)
		}
	}
	for _, pattern := range excludes {
		pattern = strings.TrimSpace(pattern)
		if pattern == "" {
			continue
		}
		if strings.ContainsAny(pattern, "\x00\r\n") {
			return "", fmt.Errorf("exclude pattern contains invalid characters")
		}
		args = append(args, "--exclude="+pattern)
	}

	if sourcePath == "/" {
		args = append(args, "--directory=/", "--", ".")
		return shellJoin(args), nil
	}

	base := path.Base(sourcePath)
	parent := path.Dir(sourcePath)
	quotedPath := shellQuote(sourcePath)
	directoryCommand := shellJoin(append(append([]string{}, args...), "--directory="+sourcePath, "--", "."))
	fileCommand := shellJoin(append(append([]string{}, args...), "--directory="+parent, "--", base))

	return "if [ -d " + quotedPath + " ] && [ ! -L " + quotedPath + " ]; then " +
		directoryCommand + "; else " + fileCommand + "; fi", nil
}

func BuildSourceTypeCommand(sourcePath string) (string, error) {
	sourcePath = path.Clean(strings.TrimSpace(sourcePath))
	if !path.IsAbs(sourcePath) || strings.ContainsAny(sourcePath, "\x00\r\n") {
		return "", fmt.Errorf("source path must be absolute")
	}
	return "if [ -d " + shellQuote(sourcePath) + " ] && [ ! -L " + shellQuote(sourcePath) + " ]; then printf 'directory\\n'; " +
		"else printf 'file\\n'; fi", nil
}

func BuildDatabaseListCommand(engine string) (string, error) {
	switch engine {
	case model.DatabaseEngineMySQL, model.DatabaseEngineMariaDB:
		query := "SELECT SCHEMA_NAME FROM INFORMATION_SCHEMA.SCHEMATA WHERE SCHEMA_NAME NOT IN ('information_schema','performance_schema','sys','mysql') ORDER BY SCHEMA_NAME"
		return "if command -v mariadb >/dev/null 2>&1; then client=mariadb; " +
			"elif command -v mysql >/dev/null 2>&1; then client=mysql; " +
			"else printf '" + noDatabaseClient + "\\n'; exit 0; fi; " +
			"if command -v mariadb-admin >/dev/null 2>&1; then admin=mariadb-admin; " +
			"elif command -v mysqladmin >/dev/null 2>&1; then admin=mysqladmin; else admin=; fi; " +
			"if [ -n \"$admin\" ] && ! \"$admin\" ping --silent >/dev/null 2>&1; then printf '" + noDatabaseClient + "\\n'; exit 0; fi; " +
			"\"$client\" --batch --skip-column-names -e " + shellQuote(query), nil

	case model.DatabaseEnginePostgreSQL:
		query := "SELECT datname FROM pg_database WHERE datistemplate = false AND datallowconn = true ORDER BY datname"
		command := "if command -v pg_isready >/dev/null 2>&1 && ! pg_isready -q; then printf '" + noDatabaseClient + "\\n'; exit 0; fi; " +
			"psql -X -A -t -q -c " + shellQuote(query)
		return postgresUserCommand(command, "psql", true), nil

	default:
		return "", fmt.Errorf("unsupported database engine %q", engine)
	}
}

func BuildDatabaseDumpCommand(engine, databaseName string) (string, error) {
	databaseName = strings.TrimSpace(databaseName)
	if databaseName == "" || strings.ContainsAny(databaseName, "\x00\r\n") {
		return "", fmt.Errorf("database name is required")
	}

	switch engine {
	case model.DatabaseEngineMySQL:
		dump := "if command -v mysqldump >/dev/null 2>&1; then dump=mysqldump; " +
			"elif command -v mariadb-dump >/dev/null 2>&1; then dump=mariadb-dump; " +
			"else echo 'mysqldump or mariadb-dump is required' >&2; exit 127; fi; " +
			"\"$dump\" --single-transaction --skip-lock-tables --routines --triggers --events --hex-blob --default-character-set=utf8mb4 -- " +
			shellQuote(databaseName)
		return dump, nil

	case model.DatabaseEngineMariaDB:
		dump := "if command -v mariadb-dump >/dev/null 2>&1; then dump=mariadb-dump; " +
			"elif command -v mysqldump >/dev/null 2>&1; then dump=mysqldump; " +
			"else echo 'mariadb-dump or mysqldump is required' >&2; exit 127; fi; " +
			"\"$dump\" --single-transaction --skip-lock-tables --routines --triggers --events --hex-blob --default-character-set=utf8mb4 -- " +
			shellQuote(databaseName)
		return dump, nil

	case model.DatabaseEnginePostgreSQL:
		command := "pg_dump --format=custom --no-owner --no-acl --dbname=" + shellQuote(databaseName)
		return postgresUserCommand(command, "pg_dump", false), nil

	default:
		return "", fmt.Errorf("unsupported database engine %q", engine)
	}
}

func BuildDatabaseDumpCheckCommand(engine string) (string, error) {
	switch engine {
	case model.DatabaseEngineMySQL, model.DatabaseEngineMariaDB:
		return "if command -v mariadb-dump >/dev/null 2>&1 || command -v mysqldump >/dev/null 2>&1; then printf 'available\\n'; else printf 'missing\\n'; fi", nil
	case model.DatabaseEnginePostgreSQL:
		return "if command -v pg_dump >/dev/null 2>&1; then printf 'available\\n'; else printf 'missing\\n'; fi", nil
	default:
		return "", fmt.Errorf("unsupported database engine %q", engine)
	}
}

func BuildMySQLGlobalsCommand() string {
	query := "SELECT CONCAT(QUOTE(User), CHAR(9), QUOTE(Host)) FROM mysql.user " +
		"WHERE User NOT IN ('root','mysql.sys','mysql.session','mysql.infoschema','mariadb.sys','debian-sys-maint') " +
		"ORDER BY User, Host"
	return "if command -v mariadb >/dev/null 2>&1; then client=mariadb; " +
		"elif command -v mysql >/dev/null 2>&1; then client=mysql; " +
		"else echo 'mysql or mariadb client is required' >&2; exit 127; fi; " +
		"users=$(\\\"$client\\\" --batch --skip-column-names -e " + shellQuote(query) + ") || exit 1; " +
		"printf '%s\\\\n' \\\"$users\\\" | while IFS=\\\"$(printf '\\\\t')\\\" read -r user host; do " +
		"[ -n \\\"$user\\\" ] || continue; " +
		"printf 'DROP USER IF EXISTS %s@%s;\\\\n' \\\"$user\\\" \\\"$host\\\"; " +
		"create=$(\\\"$client\\\" --batch --skip-column-names -e \\\"SHOW CREATE USER $user@$host\\\") || exit 1; " +
		"printf '%s\\\\n' \\\"$create\\\" | cut -f2- | sed 's/;*$/;/'; " +
		"grants=$(\\\"$client\\\" --batch --skip-column-names -e \\\"SHOW GRANTS FOR $user@$host\\\") || exit 1; " +
		"printf '%s\\\\n' \\\"$grants\\\" | sed 's/;*$/;/'; done"
}

func BuildPostgreSQLGlobalsCommand() string {
	return postgresUserCommand("pg_dumpall --globals-only", "pg_dumpall", false)
}

func ParseDatabaseList(output string) ([]string, bool) {
	lines := strings.Split(strings.TrimSpace(output), "\n")
	if len(lines) == 1 && strings.TrimSpace(lines[0]) == noDatabaseClient {
		return []string{}, false
	}
	result := make([]string, 0, len(lines))
	seen := make(map[string]struct{}, len(lines))
	for _, line := range lines {
		name := strings.TrimSpace(line)
		if name == "" || name == noDatabaseClient {
			continue
		}
		if _, exists := seen[name]; exists {
			continue
		}
		seen[name] = struct{}{}
		result = append(result, name)
	}
	return result, true
}

func postgresUserCommand(command, requiredBinary string, optionalClient bool) string {
	if optionalClient {
		command = "if ! command -v " + requiredBinary + " >/dev/null 2>&1; then printf '" + noDatabaseClient + "\\n'; exit 0; fi; " + command
	} else {
		command = "if ! command -v " + requiredBinary + " >/dev/null 2>&1; then echo '" + requiredBinary + " is required' >&2; exit 127; fi; " + command
	}
	return "if [ \"$(id -u)\" -eq 0 ] && id postgres >/dev/null 2>&1; then " +
		"if command -v runuser >/dev/null 2>&1; then runuser -u postgres -- sh -c " + shellQuote(command) + "; " +
		"else sudo -n -u postgres -- sh -c " + shellQuote(command) + "; fi; " +
		"else sh -c " + shellQuote(command) + "; fi"
}

func shellJoin(args []string) string {
	quoted := make([]string, 0, len(args))
	for _, arg := range args {
		quoted = append(quoted, shellQuote(arg))
	}
	return strings.Join(quoted, " ")
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

func BuildSourceCheckCommand(sourcePath string) (string, error) {
	sourcePath = path.Clean(strings.TrimSpace(sourcePath))
	if !path.IsAbs(sourcePath) || strings.ContainsAny(sourcePath, "\x00\r\n") {
		return "", fmt.Errorf("source path must be absolute")
	}
	quoted := shellQuote(sourcePath)
	return "if [ -e " + quoted + " ] || [ -L " + quoted + " ]; then " +
		"if [ -r " + quoted + " ]; then printf 'readable\\n'; else printf 'unreadable\\n'; fi; " +
		"else printf 'missing\\n'; fi", nil
}

func BuildSourceSizeCommand(sourcePath string) (string, error) {
	sourcePath = path.Clean(strings.TrimSpace(sourcePath))
	if !path.IsAbs(sourcePath) || strings.ContainsAny(sourcePath, "\x00\r\n") {
		return "", fmt.Errorf("source path must be absolute")
	}
	return "du -sb -- " + shellQuote(sourcePath) + " 2>/dev/null | awk '{sum += $1} END {print sum+0}'", nil
}

func BuildDatabaseSizeCommand(engine, databaseName string) (string, error) {
	databaseName = strings.TrimSpace(databaseName)
	if databaseName == "" { return "", fmt.Errorf("database name is required") }
	switch engine {
	case model.DatabaseEngineMySQL, model.DatabaseEngineMariaDB:
		filter := "table_schema NOT IN ('information_schema','performance_schema','sys','mysql')"
		if databaseName != "*" {
			escaped := strings.ReplaceAll(databaseName, "'", "''")
			filter = "table_schema = '" + escaped + "'"
		}
		query := "SELECT COALESCE(SUM(data_length + index_length),0) FROM information_schema.tables WHERE " + filter
		return "if command -v mariadb >/dev/null 2>&1; then client=mariadb; elif command -v mysql >/dev/null 2>&1; then client=mysql; else exit 127; fi; \"$client\" --batch --skip-column-names -e " + shellQuote(query), nil
	case model.DatabaseEnginePostgreSQL:
		query := "SELECT COALESCE(SUM(pg_database_size(datname)),0) FROM pg_database WHERE datistemplate = false AND datallowconn = true"
		if databaseName != "*" {
			escaped := strings.ReplaceAll(databaseName, "'", "''")
			query = "SELECT pg_database_size('" + escaped + "')"
		}
		return postgresUserCommand("psql -X -A -t -q -c "+shellQuote(query), "psql", true), nil
	default:
		return "", fmt.Errorf("unsupported database engine %q", engine)
	}
}
