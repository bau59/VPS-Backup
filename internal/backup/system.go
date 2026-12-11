package backup

import (
	"fmt"
	"path"
	"strconv"
	"strings"

	"github.com/bau59/vps-backup/internal/model"
)

type SystemStream struct {
	Name            string
	Filename        string
	Kind            string
	SourcePath      string
	SourcePaths     []string
	ExcludePatterns []string
	Command         string
	Optional        bool
	PresenceCommand string
	RequiresRoot    bool
}

func BuildSystemComponentStreams(component string, excludes []string) ([]SystemStream, error) {
	archive := func(name, filename, kind string, paths, patterns []string) (SystemStream, error) {
		commandPaths := append([]string{}, paths...)
		command, err := buildSystemTarCommand(commandPaths, patterns, true)
		if err != nil {
			return SystemStream{}, err
		}
		return SystemStream{
			Name:             name,
			Filename:         filename,
			Kind:             kind,
			SourcePath:       strings.Join(absolutePaths(paths), ", "),
			SourcePaths:      absolutePaths(paths),
			ExcludePatterns: append([]string{}, patterns...),
			Command:          command,
			RequiresRoot:     true,
		}, nil
	}

	switch component {
	case model.SystemComponentOpenGoPanel:
		files, err := archive(
			"Open Go Panel files",
			"panel-config.tar",
			"system-open-go-panel",
			[]string{
				"/etc/open-go-panel",
				"/var/lib/open-go-panel/apps.json",
				"/var/lib/open-go-panel/databases.json",
				"/var/lib/open-go-panel/caddy-sites.json",
				"/var/lib/open-go-panel/runners",
				"/var/lib/open-go-panel/env",
				"/usr/local/lib/open-go-panel/ioncube",
				"/usr/local/bin/open-go-panel",
				"/etc/systemd/system/open-go-panel.service",
				"/etc/systemd/system/open-go-panel-mcp.service",
				"/etc/systemd/system/open-go-panel-app-*.service",
				"/etc/systemd/system/open-go-panel-app-*.service.d",
				"/etc/systemd/system/open-go-panel-cron-*.service",
				"/etc/systemd/system/open-go-panel-cron-*.timer",
				"/etc/systemd/journald@open-go-panel-*.conf",
				"/etc/php/*/fpm/pool.d/ogp-app-*.conf",
				"/etc/php/*/mods-available/*ioncube*.ini",
				"/etc/php/*/fpm/conf.d/*ioncube*.ini",
				"/etc/mysql/mysql.conf.d/99-open-go-panel.cnf",
			},
			excludes,
		)
		if err != nil {
			return nil, err
		}
		database, err := BuildSQLiteDumpCommand("/var/lib/open-go-panel/panel.db")
		if err != nil {
			return nil, err
		}
		presenceCommand, err := BuildSystemComponentPresenceCommand("/var/lib/open-go-panel/panel.db")
		if err != nil {
			return nil, err
		}
		files.Optional = true
		files.PresenceCommand = presenceCommand
		return []SystemStream{
			files,
			{
				Name:            "Open Go Panel SQLite state",
				Filename:        "panel-state.sql",
				Kind:            "system-open-go-panel-database",
				SourcePath:      "/var/lib/open-go-panel/panel.db",
				Command:         database,
				Optional:        true,
				PresenceCommand: presenceCommand,
			},
		}, nil

	case model.SystemComponentApplications:
		item, err := archive(
			"Applications and projects",
			"applications.tar",
			"system-applications",
			[]string{"/home", "/srv", "/var/www", "/opt"},
			excludes,
		)
		if err != nil {
			return nil, err
		}
		return []SystemStream{item}, nil

	case model.SystemComponentServerFiles:
		patterns := append([]string{}, excludes...)
		patterns = append(patterns,
			"./proc", "./sys", "./dev", "./run", "./tmp", "./var/tmp",
			"./mnt", "./media", "./lost+found",
			"./var/lib/mysql", "./var/lib/postgresql", "./var/lib/docker",
			"./var/lib/containerd", "./var/lib/open-go-panel",
			"./etc/open-go-panel", "./usr/local/bin/open-go-panel",
			"./usr/local/lib/open-go-panel", "./var/log", "./var/cache",
		)
		command, err := BuildTarCommand("/", patterns)
		if err != nil {
			return nil, err
		}
		resticExcludes := append([]string{}, excludes...)
		for _, pattern := range patterns[len(excludes):] {
			pattern = strings.TrimPrefix(pattern, "./")
			if pattern != "" {
				resticExcludes = append(resticExcludes, "/"+strings.TrimPrefix(pattern, "/"))
			}
		}
		return []SystemStream{{
			Name:             "Server filesystem",
			Filename:         "server-files.tar",
			Kind:             "system-server-files",
			SourcePath:       "/",
			SourcePaths:      []string{"/"},
			ExcludePatterns: resticExcludes,
			Command:          requireRoot(command),
			RequiresRoot:     true,
		}}, nil

	case model.SystemComponentCaddy:
		item, err := archive(
			"Caddy configuration and certificates",
			"caddy.tar",
			"system-caddy",
			[]string{"/etc/caddy", "/var/lib/caddy"},
			excludes,
		)
		if err != nil {
			return nil, err
		}
		return []SystemStream{item}, nil

	case model.SystemComponentNginx:
		item, err := archive(
			"Nginx configuration",
			"nginx.tar",
			"system-nginx",
			[]string{"/etc/nginx", "/var/lib/nginx"},
			excludes,
		)
		if err != nil {
			return nil, err
		}
		return []SystemStream{item}, nil

	case model.SystemComponentUsers:
		item, err := archive(
			"System users and groups",
			"users.tar",
			"system-users",
			[]string{
				"/etc/passwd", "/etc/group", "/etc/shadow", "/etc/gshadow",
				"/etc/subuid", "/etc/subgid", "/etc/sudoers", "/etc/sudoers.d",
				"/etc/skel", "/etc/login.defs",
			},
			excludes,
		)
		if err != nil {
			return nil, err
		}
		return []SystemStream{item}, nil

	case model.SystemComponentSystem:
		item, err := archive(
			"Operating system configuration",
			"os-config.tar",
			"system-os-config",
			[]string{
				"/etc", "/var/lib/dpkg/status", "/var/lib/apt/extended_states",
			},
			excludes,
		)
		if err != nil {
			return nil, err
		}
		return []SystemStream{item}, nil

	case model.SystemComponentSystemd:
		item, err := archive(
			"Systemd units and overrides",
			"systemd.tar",
			"system-systemd",
			[]string{
				"/etc/systemd/system", "/etc/systemd/system-preset",
				"/etc/systemd/user", "/etc/systemd/user-preset",
			},
			excludes,
		)
		if err != nil {
			return nil, err
		}
		return []SystemStream{item}, nil

	case model.SystemComponentCron:
		item, err := archive(
			"Cron configuration and user schedules",
			"cron.tar",
			"system-cron",
			[]string{
				"/etc/crontab", "/etc/cron.d", "/etc/cron.hourly",
				"/etc/cron.daily", "/etc/cron.weekly", "/etc/cron.monthly",
				"/var/spool/cron", "/var/spool/cron/crontabs",
			},
			excludes,
		)
		if err != nil {
			return nil, err
		}
		return []SystemStream{item}, nil

	case model.SystemComponentDocker:
		item, err := archive(
			"Docker configuration, containers and volumes",
			"docker.tar",
			"system-docker",
			[]string{
				"/etc/docker", "/etc/containerd",
				"/var/lib/docker/containers", "/var/lib/docker/volumes",
			},
			append(append([]string{}, excludes...),
				"var/lib/docker/containers/*/*-json.log",
				"var/lib/docker/containers/*/*-json.log.*",
			),
		)
		if err != nil {
			return nil, err
		}
		return []SystemStream{item}, nil

	case model.SystemComponentSSH:
		item, err := archive(
			"SSH configuration and host keys",
			"ssh.tar",
			"system-ssh",
			[]string{"/etc/ssh", "/var/lib/ssh"},
			excludes,
		)
		if err != nil {
			return nil, err
		}
		return []SystemStream{item}, nil

	case model.SystemComponentFirewall:
		item, err := archive(
			"Firewall configuration",
			"firewall.tar",
			"system-firewall",
			[]string{
				"/etc/ufw", "/etc/default/ufw", "/etc/nftables.conf",
				"/etc/iptables", "/etc/ip6tables",
			},
			excludes,
		)
		if err != nil {
			return nil, err
		}
		return []SystemStream{item}, nil

	default:
		return nil, fmt.Errorf("unsupported server component %q", component)
	}
}

func BuildSystemComponentPresenceCommand(sourcePath string) (string, error) {
	sourcePath = path.Clean(strings.TrimSpace(sourcePath))
	if !path.IsAbs(sourcePath) || strings.ContainsAny(sourcePath, string([]byte{0, 10, 13})) {
		return "", fmt.Errorf("system component presence path must be absolute")
	}
	return "if [ \"$(id -u)\" -ne 0 ]; then echo 'system component operation requires root SSH access' >&2; exit 1; fi; " +
		"if [ -r " + shellQuote(sourcePath) + " ]; then printf 'present\\n'; else printf 'missing\\n'; fi", nil
}

func BuildSQLiteDumpCommand(databasePath string) (string, error) {
	databasePath = path.Clean(strings.TrimSpace(databasePath))
	if !path.IsAbs(databasePath) || strings.ContainsAny(databasePath, string([]byte{0, 10, 13})) {
		return "", fmt.Errorf("SQLite database path must be absolute")
	}

	script := "import sqlite3,sys; p=" + strconv.Quote(databasePath) +
		"; c=sqlite3.connect('file:'+p+'?mode=ro',uri=True); c.execute('BEGIN'); " +
		"sys.stdout.writelines(line+'\\n' for line in c.iterdump() " +
		"if not line.startswith('INSERT INTO \"mcp_connections\"')); c.close()"
	return "if [ \"$(id -u)\" -ne 0 ]; then echo 'system component operation requires root SSH access' >&2; exit 1; fi; " +
		"if [ ! -r " + shellQuote(databasePath) + " ]; then echo 'SQLite database is missing or unreadable: " + databasePath + "' >&2; exit 1; fi; " +
		"exec python3 -c " + shellQuote(script), nil
}

func buildSystemTarCommand(paths, excludes []string, allowEmpty bool) (string, error) {
	if len(paths) == 0 {
		return "", fmt.Errorf("system component has no source paths")
	}
	for i, source := range paths {
		source = strings.TrimSpace(source)
		if !strings.HasPrefix(source, "/") || strings.ContainsAny(source, string([]byte{0, 10, 13})) || strings.Contains(source, "/../") {
			return "", fmt.Errorf("invalid system source path %q", source)
		}
		paths[i] = strings.TrimPrefix(path.Clean(source), "/")
	}
	for _, pattern := range excludes {
		if strings.ContainsAny(pattern, string([]byte{0, 10, 13})) {
			return "", fmt.Errorf("exclude pattern contains invalid characters")
		}
	}

	var command strings.Builder
	command.WriteString("if [ \"$(id -u)\" -ne 0 ]; then echo 'system component operation requires root SSH access' >&2; exit 1; fi; ")
	command.WriteString("cd / || exit 1; set --; for path in ")
	command.WriteString(strings.Join(paths, " "))
	command.WriteString("; do if [ -e \"/$path\" ] || [ -L \"/$path\" ]; then set -- \"$@\" \"$path\"; fi; done; ")
	if allowEmpty {
		command.WriteString("if [ \"$#\" -eq 0 ]; then exec tar --create --file=- --directory=/ --files-from=/dev/null; fi; ")
	} else {
		command.WriteString("if [ \"$#\" -eq 0 ]; then echo 'none of the component paths exists' >&2; exit 1; fi; ")
	}

	args := []string{"tar", "--create", "--file=-", "--numeric-owner", "--acls", "--xattrs", "--directory=/"}
	for _, pattern := range excludes {
		args = append(args, "--exclude="+pattern)
	}
	args = append(args, "--")
	quotedArgs := make([]string, len(args))
	for i, arg := range args {
		quotedArgs[i] = shellQuote(arg)
	}
	command.WriteString("exec ")
	command.WriteString(strings.Join(quotedArgs, " "))
	command.WriteString(" \"$@\"")
	return command.String(), nil
}

func absolutePaths(paths []string) []string {
	result := make([]string, len(paths))
	for i, item := range paths {
		result[i] = path.Clean(item)
	}
	return result
}

func requireRoot(command string) string {
	return "if [ \"$(id -u)\" -ne 0 ]; then echo 'system component operation requires root SSH access' >&2; exit 1; fi; " + command
}

func BuildSystemComponentCheckCommand(component string) (string, error) {
	streams, err := BuildSystemComponentStreams(component, nil)
	if err != nil { return "", err }
	paths := make([]string, 0)
	for _, stream := range streams {
		for _, raw := range strings.Split(stream.SourcePath, ",") {
			value := strings.TrimSpace(raw)
			if value == "" { continue }
			if strings.ContainsAny(value, "\x00\r\n;|&$(){}") || strings.Contains(value, "/../") || value == ".." {
				return "", fmt.Errorf("invalid built-in component path %q", value)
			}
			if !strings.HasPrefix(value, "/") { value = "/" + value }
			paths = append(paths, value)
		}
	}
	if len(paths) == 0 { return "", fmt.Errorf("system component %q has no paths", component) }
	var command strings.Builder
	command.WriteString("if [ \"$(id -u)\" -ne 0 ]; then echo 'system component check requires root SSH access' >&2; exit 1; fi; found=0; for p in ")
	command.WriteString(strings.Join(paths, " "))
	command.WriteString("; do if [ -e \"$p\" ] || [ -L \"$p\" ]; then printf '%s\\n' \"$p\"; found=1; fi; done; if [ \"$found\" -eq 0 ]; then printf 'missing\\n'; fi")
	return command.String(), nil
}

func BuildSystemComponentSizeCommand(component string) (string, error) {
	streams, err := BuildSystemComponentStreams(component, nil)
	if err != nil { return "", err }
	paths := make([]string, 0)
	for _, stream := range streams {
		for _, raw := range strings.Split(stream.SourcePath, ",") {
			value := strings.TrimSpace(raw)
			if value == "" { continue }
			if strings.ContainsAny(value, "\x00\r\n;|&$(){}") || strings.Contains(value, "/../") || value == ".." {
				return "", fmt.Errorf("invalid built-in component path %q", value)
			}
			if !strings.HasPrefix(value, "/") { value = "/" + value }
			paths = append(paths, value)
		}
	}
	if len(paths) == 0 { return "", fmt.Errorf("system component %q has no paths", component) }
	var command strings.Builder
	command.WriteString("if [ \"$(id -u)\" -ne 0 ]; then exit 1; fi; total=0; for p in ")
	command.WriteString(strings.Join(paths, " "))
	command.WriteString("; do if [ -e \"$p\" ] || [ -L \"$p\" ]; then size=$(du -sb -- \"$p\" 2>/dev/null | awk '{print $1}'); total=$((total + size)); fi; done; printf '%s\\n' \"$total\"")
	return command.String(), nil
}
