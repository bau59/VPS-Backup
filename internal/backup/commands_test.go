package backup

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/bau59/vps-backup/internal/model"
)

func TestBuildTarCommandQuotesSourceAndExcludes(t *testing.T) {
	command, err := BuildTarCommand("/srv/site with 'quote'", []string{"cache/", "*.log", "a'b"})
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{
		"--exclude=cache/",
		"--exclude=*.log",
		"--directory=/srv/site with",
	} {
		if !strings.Contains(command, expected) {
			t.Fatalf("tar command %q does not contain %q", command, expected)
		}
	}
	if !strings.Contains(command, "'\"'\"'") {
		t.Fatalf("single quote in source or exclude was not escaped: %s", command)
	}
}

func TestBuildTarCommandExcludesVirtualFilesystemsForRoot(t *testing.T) {
	command, err := BuildTarCommand("/", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, excluded := range []string{"./proc", "./sys", "./dev", "./run", "./tmp", "./var/tmp"} {
		if !strings.Contains(command, excluded) {
			t.Fatalf("root tar command does not exclude %s: %s", excluded, command)
		}
	}
}

func TestBuildTarCommandRejectsRelativePathAndInvalidExclude(t *testing.T) {
	if _, err := BuildTarCommand("relative", nil); err == nil {
		t.Fatal("expected relative path error")
	}
	if _, err := BuildTarCommand("/srv/site", []string{"bad" + string(rune(10)) + "pattern"}); err == nil {
		t.Fatal("expected invalid exclude pattern error")
	}
}

func TestBuildDatabaseCommands(t *testing.T) {
	mysql, err := BuildDatabaseDumpCommand(model.DatabaseEngineMySQL, "production db")
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"mysqldump", "--single-transaction", "--routines", "--triggers", "--events", "'production db'"} {
		if !strings.Contains(mysql, expected) {
			t.Fatalf("MySQL command %q does not contain %q", mysql, expected)
		}
	}

	postgres, err := BuildDatabaseDumpCommand(model.DatabaseEnginePostgreSQL, "production db")
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"pg_dump", "--format=custom", "--no-owner", "--no-acl", "--dbname=", "production db", "runuser -u postgres"} {
		if !strings.Contains(postgres, expected) {
			t.Fatalf("PostgreSQL command %q does not contain %q", postgres, expected)
		}
	}
}

func TestBuildDatabaseListCommands(t *testing.T) {
	mysql, err := BuildDatabaseListCommand(model.DatabaseEngineMySQL)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(mysql, "INFORMATION_SCHEMA.SCHEMATA") ||
		!strings.Contains(mysql, "performance_schema") ||
		!strings.Contains(mysql, "mysqladmin") ||
		!strings.Contains(mysql, "mariadb-admin") ||
		!strings.Contains(mysql, shellQuote("SELECT SCHEMA_NAME FROM INFORMATION_SCHEMA.SCHEMATA WHERE SCHEMA_NAME NOT IN ('information_schema','performance_schema','sys','mysql') ORDER BY SCHEMA_NAME")) {
		t.Fatalf("unexpected MySQL database discovery command: %s", mysql)
	}

	postgres, err := BuildDatabaseListCommand(model.DatabaseEnginePostgreSQL)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(postgres, "pg_database") ||
		!strings.Contains(postgres, "datistemplate = false") ||
		!strings.Contains(postgres, "pg_isready") {
		t.Fatalf("unexpected PostgreSQL database discovery command: %s", postgres)
	}
}

func TestParseDatabaseList(t *testing.T) {
	names, available := ParseDatabaseList(strings.Join([]string{"app", "mysql", "app"}, string(rune(10))))
	if !available {
		t.Fatal("database client should be marked available")
	}
	if len(names) != 2 || names[0] != "app" || names[1] != "mysql" {
		t.Fatalf("unexpected database names: %#v", names)
	}

	names, available = ParseDatabaseList(noDatabaseClient)
	if available || len(names) != 0 {
		t.Fatalf("missing client result = %#v, %v", names, available)
	}
}

func TestBuildDatabaseDumpCommandRejectsInvalidName(t *testing.T) {
	if _, err := BuildDatabaseDumpCommand(model.DatabaseEngineMySQL, "bad"+string(rune(10))+"name"); err == nil {
		t.Fatal("expected invalid database name error")
	}
	if _, err := BuildDatabaseDumpCommand("unknown", "db"); err == nil {
		t.Fatal("expected unsupported database engine error")
	}
}

func TestBuildSourceTypeCommand(t *testing.T) {
	command, err := BuildSourceTypeCommand("/srv/my app")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(command, " -d '/srv/my app' ") || !strings.Contains(command, "! -L '/srv/my app'") {
		t.Fatalf("source type command does not distinguish directories from symlinks: %s", command)
	}
	if _, err := BuildSourceTypeCommand("relative"); err == nil {
		t.Fatal("expected relative source path to be rejected")
	}
}

func TestBuildMySQLGlobalsCommandExportsNonSystemAccounts(t *testing.T) {
	command := BuildMySQLGlobalsCommand()
	for _, expected := range []string{
		"mysql.user",
		"SHOW CREATE USER",
		"SHOW GRANTS FOR",
		"DROP USER IF EXISTS",
		"debian-sys-maint",
		"mariadb.sys",
		`users=$("$client" --batch --skip-column-names -e `,
		`create=$("$client" --batch --skip-column-names -e "SHOW CREATE USER $user@$host")`,
		`grants=$("$client" --batch --skip-column-names -e "SHOW GRANTS FOR $user@$host")`,
		`printf '%s\n' "$create"`,
		"done <<EOF\n$users\nEOF",
	} {
		if !strings.Contains(command, expected) {
			t.Fatalf("MySQL globals command %q does not contain %q", command, expected)
		}
	}
	if strings.Contains(command, `\"$client\"`) {
		t.Fatalf("MySQL globals command contains escaped literal quotes: %s", command)
	}
}
func TestBuildMySQLGlobalsCommandHasValidBashSyntax(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is not installed")
	}
	command := exec.Command(bash, "-n", "-c", BuildMySQLGlobalsCommand())
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("generated MySQL globals command has invalid Bash syntax: %v: %s", err, output)
	}
}

func TestBuildSourceCheckCommand(t *testing.T) {
	command, err := BuildSourceCheckCommand("/srv/my app")
	if err != nil { t.Fatal(err) }
	if !strings.Contains(command, " -e '/srv/my app' ") || !strings.Contains(command, " -r '/srv/my app' ") {
		t.Fatalf("unexpected source check command: %s", command)
	}
	if _, err := BuildSourceCheckCommand("relative/path"); err == nil { t.Fatal("expected relative path rejection") }
}

func TestBuildSourceAndDatabaseSizeCommands(t *testing.T) {
	source, err := BuildSourceSizeCommand("/srv/my app")
	if err != nil { t.Fatal(err) }
	if !strings.Contains(source, "du -sb -- '/srv/my app'") { t.Fatalf("unexpected source size command: %s", source) }
	mysql, err := BuildDatabaseSizeCommand(model.DatabaseEngineMySQL, "prod'db")
	if err != nil { t.Fatal(err) }
	if !strings.Contains(mysql, "information_schema.tables") || !strings.Contains(mysql, "prod") || strings.Contains(mysql, "prod'db") { t.Fatalf("unsafe or incomplete MySQL size command: %s", mysql) }
	postgres, err := BuildDatabaseSizeCommand(model.DatabaseEnginePostgreSQL, "*")
	if err != nil { t.Fatal(err) }
	if !strings.Contains(postgres, "pg_database_size(datname)") { t.Fatalf("unexpected PostgreSQL size command: %s", postgres) }
	if _, err := BuildDatabaseDumpCheckCommand("unknown"); err == nil { t.Fatal("expected unsupported database engine error") }
}
