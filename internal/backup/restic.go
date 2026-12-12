package backup

import (
	"fmt"
	"net"
	"net/url"
	"path"
	"strings"
)

type ResticBackupCommand struct {
	BinaryPath      string
	RepositoryURL   string
	PasswordFile    string
	CacheDirectory  string
	Host            string
	Tags            []string
	ParentSnapshot  string
	ExcludePatterns []string
	SourcePaths     []string
	ExpandGlobs     bool
	RequiresRoot    bool
}

func BuildResticBackupCommand(options ResticBackupCommand) (string, error) {
	if !path.IsAbs(options.BinaryPath) || strings.ContainsAny(options.BinaryPath, "\x00\r\n") {
		return "", fmt.Errorf("remote Restic binary path must be absolute")
	}
	if !path.IsAbs(options.PasswordFile) || strings.ContainsAny(options.PasswordFile, "\x00\r\n") {
		return "", fmt.Errorf("remote Restic password file path must be absolute")
	}
	if !path.IsAbs(options.CacheDirectory) || strings.ContainsAny(options.CacheDirectory, "\x00\r\n") {
		return "", fmt.Errorf("remote Restic cache directory must be absolute")
	}
	if err := validateLocalRESTRepositoryURL(options.RepositoryURL); err != nil {
		return "", err
	}
	if strings.TrimSpace(options.Host) == "" || strings.ContainsAny(options.Host, "\x00\r\n") {
		return "", fmt.Errorf("Restic snapshot host is required")
	}
	if len(options.SourcePaths) == 0 {
		return "", fmt.Errorf("at least one Restic source path is required")
	}
	for _, source := range options.SourcePaths {
		if !path.IsAbs(source) || strings.ContainsAny(source, "\x00\r\n;|&$(){}") || strings.Contains(source, "/../") {
			return "", fmt.Errorf("invalid absolute Restic source path %q", source)
		}
	}
	for _, pattern := range options.ExcludePatterns {
		if strings.ContainsAny(pattern, "\x00\r\n") {
			return "", fmt.Errorf("Restic exclude pattern contains invalid characters")
		}
	}
	for _, tag := range options.Tags {
		if strings.TrimSpace(tag) == "" || strings.ContainsAny(tag, "\x00\r\n") {
			return "", fmt.Errorf("invalid Restic snapshot tag")
		}
	}
	if options.ParentSnapshot != "" && !validResticSnapshotID(options.ParentSnapshot) {
		return "", fmt.Errorf("invalid Restic parent snapshot ID")
	}

	args := []string{"--retry-lock", "30m", "backup", "--json", "--host", options.Host}
	for _, tag := range options.Tags {
		args = append(args, "--tag", tag)
	}
	if options.ParentSnapshot != "" {
		args = append(args, "--parent", options.ParentSnapshot)
	}
	for _, pattern := range options.ExcludePatterns {
		if strings.TrimSpace(pattern) == "" {
			continue
		}
		args = append(args, "--exclude", pattern)
	}
	args = append(args, "--")
	quotedArgs := make([]string, len(args))
	for i, arg := range args {
		quotedArgs[i] = shellQuote(arg)
	}

	var command strings.Builder
	cleanupCommand := "rm -f -- " + shellQuote(options.PasswordFile)
	command.WriteString("trap ")
	command.WriteString(shellQuote(cleanupCommand))
	command.WriteString(" EXIT; trap 'exit 129' HUP; trap 'exit 130' INT; trap 'exit 143' TERM; ")
	if options.RequiresRoot {
		command.WriteString("if [ \"$(id -u)\" -ne 0 ]; then echo 'this backup item requires root SSH access' >&2; exit 1; fi; ")
	}
	command.WriteString("umask 077; mkdir -p -- ")
	command.WriteString(shellQuote(options.CacheDirectory))
	command.WriteString(" || exit 1; ")
	command.WriteString("export RESTIC_REPOSITORY=")
	command.WriteString(shellQuote(options.RepositoryURL))
	command.WriteString(" RESTIC_PASSWORD_FILE=")
	command.WriteString(shellQuote(options.PasswordFile))
	command.WriteString(" RESTIC_CACHE_DIR=")
	command.WriteString(shellQuote(options.CacheDirectory))
	command.WriteString("; ")

	if options.ExpandGlobs {
		command.WriteString("set --; for pattern in ")
		patterns := make([]string, len(options.SourcePaths))
		for i, source := range options.SourcePaths {
			patterns[i] = shellQuote(source)
		}
		command.WriteString(strings.Join(patterns, " "))
		command.WriteString("; do for candidate in $pattern; do if [ -e \"$candidate\" ] || [ -L \"$candidate\" ]; then set -- \"$@\" \"$candidate\"; fi; done; done; ")
		command.WriteString("if [ \"$#\" -eq 0 ]; then echo 'none of the selected component paths exists' >&2; exit 1; fi; ")
		command.WriteString("")
		command.WriteString(shellQuote(options.BinaryPath))
		command.WriteByte(' ')
		command.WriteString(strings.Join(quotedArgs, " "))
		command.WriteString(" \"$@\"")
		return command.String(), nil
	}

	command.WriteString("")
	command.WriteString(shellQuote(options.BinaryPath))
	command.WriteByte(' ')
	command.WriteString(strings.Join(quotedArgs, " "))
	for _, source := range options.SourcePaths {
		command.WriteByte(' ')
		command.WriteString(shellQuote(source))
	}
	return command.String(), nil
}

func validateLocalRESTRepositoryURL(value string) error {
	if !strings.HasPrefix(value, "rest:") {
		return fmt.Errorf("Restic repository must use the local REST backend")
	}
	parsed, err := url.Parse(strings.TrimPrefix(value, "rest:"))
	if err != nil || parsed.Scheme != "http" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("invalid local Restic REST repository URL")
	}
	host, port, err := net.SplitHostPort(parsed.Host)
	if err != nil || net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback() || port == "" {
		return fmt.Errorf("Restic REST repository must bind to a loopback address")
	}
	return nil
}

func validResticSnapshotID(value string) bool {
	if len(value) < 8 || len(value) > 64 {
		return false
	}
	for _, char := range value {
		if !((char >= '0' && char <= '9') || (char >= 'a' && char <= 'f')) {
			return false
		}
	}
	return true
}
