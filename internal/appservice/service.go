package appservice

import (
	"context"
	"github.com/bau59/vps-backup/internal/backup"
	"errors"
	"fmt"
	"net"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/bau59/vps-backup/internal/config"
	"github.com/bau59/vps-backup/internal/model"
	"github.com/bau59/vps-backup/internal/restic"
	"github.com/bau59/vps-backup/internal/securestore"
	"github.com/bau59/vps-backup/internal/sshclient"
	"github.com/google/uuid"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// Version is set by the build from build/config.yml.
var Version = "dev"

type AppService struct {
	store *config.Store
	vault *securestore.Vault
	snapshotValidationMu sync.Mutex
	snapshotValidationCache map[string]time.Time
}

func New() (*AppService, error) {
	store, err := config.Open()
	if err != nil {
		return nil, err
	}
	return &AppService{
		store: store,
		vault: securestore.New(),
	}, nil
}

func (s *AppService) GetAppInfo() model.AppInfo {
	return model.AppInfo{
		Name:    "VPS Backup",
		Version: Version,
		OS:      runtime.GOOS,
		Arch:    runtime.GOARCH,
	}
}

func (s *AppService) GetServers() ([]model.Server, error) {
	return s.store.Snapshot().Servers, nil
}

func (s *AppService) GetProfiles() ([]model.Profile, error) {
	profiles := s.store.Snapshot().Profiles
	for i := range profiles {
		if profiles[i].Retention.KeepLast == 0 && profiles[i].Retention.KeepDaily == 0 && profiles[i].Retention.KeepWeekly == 0 && profiles[i].Retention.KeepMonthly == 0 && profiles[i].Retention.KeepYearly == 0 {
			profiles[i].Retention.KeepLast = 7
			profiles[i].Retention.KeepDaily = 7
			profiles[i].Retention.KeepWeekly = 4
			profiles[i].Retention.KeepMonthly = 12
			profiles[i].Retention.KeepYearly = 2
		}
		if profiles[i].Schedule.Frequency == "" { profiles[i].Schedule.Frequency = "daily" }
		if profiles[i].Schedule.Time == "" { profiles[i].Schedule.Time = "02:00" }
		if profiles[i].Schedule.Timezone == "" { profiles[i].Schedule.Timezone = "Local" }
		if profiles[i].Schedule.IntervalMinutes == 0 { profiles[i].Schedule.IntervalMinutes = 60 }
		if profiles[i].Preset == "" {
			profiles[i].Preset = model.ProfilePresetCustom
		}
		if len(profiles[i].Items) == 0 {
			profiles[i].Items = legacyBackupItems(profiles[i])
			if len(profiles[i].Items) == 0 {
				for _, preset := range s.GetProfileOptions().Presets {
					if preset.ID == profiles[i].Preset { profiles[i].Items = preset.Items; break }
				}
			}
		}
		if profiles[i].Items == nil {
			profiles[i].Items = []model.BackupItem{}
		}
		if len(profiles[i].Targets) == 0 {
			if len(profiles[i].Items) > 0 {
				profiles[i].Targets = backupTargets(profiles[i].Items)
			} else {
				profiles[i].Targets = []string{model.BackupTargetFiles}
			}
		}
		if profiles[i].IncludePaths == nil {
			profiles[i].IncludePaths = []string{}
		}
		if profiles[i].ExcludePatterns == nil {
			profiles[i].ExcludePatterns = []string{}
		}
	}
	return profiles, nil
}

func (s *AppService) GetProfileOptions() model.ProfileOptions {
	openGoPanelItems := []model.BackupItem{
		databaseBackupItem(),
		systemBackupItem(model.SystemComponentOpenGoPanel),
		systemBackupItem(model.SystemComponentApplications),
		systemBackupItem(model.SystemComponentCaddy),
		systemBackupItem(model.SystemComponentUsers),
		systemBackupItem(model.SystemComponentSystem),
		systemBackupItem(model.SystemComponentSystemd),
		systemBackupItem(model.SystemComponentCron),
		systemBackupItem(model.SystemComponentDocker),
		systemBackupItem(model.SystemComponentSSH),
		systemBackupItem(model.SystemComponentFirewall),
	}
	fullServerItems := []model.BackupItem{
		databaseBackupItem(),
		systemBackupItem(model.SystemComponentOpenGoPanel),
		systemBackupItem(model.SystemComponentServerFiles),
		systemBackupItem(model.SystemComponentUsers),
		systemBackupItem(model.SystemComponentSystem),
		systemBackupItem(model.SystemComponentSystemd),
		systemBackupItem(model.SystemComponentCron),
		systemBackupItem(model.SystemComponentDocker),
		systemBackupItem(model.SystemComponentCaddy),
		systemBackupItem(model.SystemComponentNginx),
		systemBackupItem(model.SystemComponentSSH),
		systemBackupItem(model.SystemComponentFirewall),
	}
	webStackItems := []model.BackupItem{
		databaseBackupItem(),
		systemBackupItem(model.SystemComponentApplications),
		systemBackupItem(model.SystemComponentCaddy),
		systemBackupItem(model.SystemComponentNginx),
	}
	return model.ProfileOptions{
		Targets: []model.BackupTarget{
			{ID: model.BackupTargetApplications, Name: "Приложения", Description: "Каталоги проектов, релизы и файлы развёртывания."},
			{ID: model.BackupTargetDatabases, Name: "Базы данных", Description: "MySQL, MariaDB, PostgreSQL и другие обнаруженные базы."},
			{ID: model.BackupTargetUsers, Name: "Пользователи", Description: "Системные учётные записи, группы и домашние каталоги."},
			{ID: model.BackupTargetSystem, Name: "Система и конфиги", Description: "Настройки ОС, /etc и определения системных служб."},
			{ID: model.BackupTargetDocker, Name: "Docker", Description: "Compose-файлы, сведения о контейнерах и volumes."},
			{ID: model.BackupTargetWebServer, Name: "Caddy / Nginx", Description: "Конфигурации веб-сервера и связанные сертификаты."},
			{ID: model.BackupTargetOpenGoPanel, Name: "Open Go Panel", Description: "Состояние, настройки и метаданные Open Go Panel."},
			{ID: model.BackupTargetFiles, Name: "Произвольные каталоги", Description: "Любые абсолютные пути, выбранные вручную через SFTP."},
		},
		Presets: []model.ProfilePreset{
			{ID: model.ProfilePresetCustom, Name: "Свой профиль", Description: "Добавьте файлы, базы данных или системные компоненты.", Targets: []string{}, Items: []model.BackupItem{}},
			{ID: model.ProfilePresetFullVPS, Name: "Полный VPS", Description: "Файлы сервера, базы данных, пользователи, службы и системные настройки.", Targets: []string{model.BackupTargetApplications, model.BackupTargetDatabases, model.BackupTargetUsers, model.BackupTargetSystem, model.BackupTargetDocker, model.BackupTargetWebServer, model.BackupTargetFiles}, Items: fullServerItems},
			{ID: model.ProfilePresetOpenGoPanel, Name: "Open Go Panel", Description: "Панель, проекты, базы, Caddy, Docker, пользователи и системные настройки для переноса на другой VPS.", Targets: []string{model.BackupTargetApplications, model.BackupTargetDatabases, model.BackupTargetUsers, model.BackupTargetSystem, model.BackupTargetDocker, model.BackupTargetWebServer, model.BackupTargetOpenGoPanel, model.BackupTargetFiles}, Items: openGoPanelItems},
			{ID: model.ProfilePresetWebStack, Name: "Веб-проекты", Description: "Приложения, базы данных и конфигурации веб-серверов.", Targets: []string{model.BackupTargetApplications, model.BackupTargetDatabases, model.BackupTargetWebServer}, Items: webStackItems},
			{ID: model.ProfilePresetDatabases, Name: "Только базы данных", Description: "Все обнаруженные базы данных с сохранением исходных имён.", Targets: []string{model.BackupTargetDatabases}, Items: []model.BackupItem{databaseBackupItem()}},
			{ID: model.ProfilePresetFiles, Name: "Файлы и каталоги", Description: "Добавьте исходные каталоги и пути восстановления.", Targets: []string{model.BackupTargetFiles}, Items: []model.BackupItem{}},
		},
	}
}

func databaseBackupItem() model.BackupItem {
	return model.BackupItem{
		Type:                model.BackupItemDatabase,
		Name:                "Все базы данных",
		DatabaseEngine:      model.DatabaseEngineAuto,
		DatabaseName:        "*",
		RestoreDatabaseName: "*",
	}
}

func systemBackupItem(component string) model.BackupItem {
	return model.BackupItem{
		Type:            model.BackupItemSystem,
		Name:            systemComponentName(component),
		SystemComponent: component,
	}
}

func systemComponentName(component string) string {
	switch component {
	case model.SystemComponentOpenGoPanel:
		return "Open Go Panel"
	case model.SystemComponentApplications:
		return "Приложения и проекты"
	case model.SystemComponentServerFiles:
		return "Файловая система сервера"
	case model.SystemComponentCaddy:
		return "Caddy"
	case model.SystemComponentNginx:
		return "Nginx"
	case model.SystemComponentUsers:
		return "Пользователи и группы"
	case model.SystemComponentSystem:
		return "Системные настройки"
	case model.SystemComponentSystemd:
		return "Systemd и службы"
	case model.SystemComponentCron:
		return "Cron"
	case model.SystemComponentDocker:
		return "Docker"
	case model.SystemComponentSSH:
		return "SSH"
	case model.SystemComponentFirewall:
		return "Firewall"
	default:
		return component
	}
}

func legacyBackupItems(profile model.Profile) []model.BackupItem {
	items := make([]model.BackupItem, 0)
	addSystem := func(component string) {
		items = append(items, systemBackupItem(component))
	}
	for _, source := range profile.IncludePaths {
		source = path.Clean(strings.TrimSpace(source))
		if source == "." || !path.IsAbs(source) {
			continue
		}
		items = append(items, model.BackupItem{
			ID:         uuid.NewSHA1(uuid.NameSpaceURL, []byte(profile.ID+":"+source)).String(),
			Name:       source,
			Type:       model.BackupItemFiles,
			SourcePath: source,
			RestorePath: source,
		})
	}
	for _, target := range profile.Targets {
		switch target {
		case model.BackupTargetDatabases:
			items = append(items, databaseBackupItem())
		case model.BackupTargetApplications:
			addSystem(model.SystemComponentApplications)
		case model.BackupTargetUsers:
			addSystem(model.SystemComponentUsers)
		case model.BackupTargetSystem:
			addSystem(model.SystemComponentSystem)
		case model.BackupTargetDocker:
			addSystem(model.SystemComponentDocker)
		case model.BackupTargetWebServer:
			addSystem(model.SystemComponentCaddy)
			addSystem(model.SystemComponentNginx)
		case model.BackupTargetOpenGoPanel:
			addSystem(model.SystemComponentOpenGoPanel)
		}
	}
	return items
}

func (s *AppService) SelectPrivateKeyFile() (string, error) {
	return application.Get().Dialog.OpenFile().
		SetTitle("Select SSH private key").
		CanChooseFiles(true).
		CanChooseDirectories(false).
		ShowHiddenFiles(true).
		AddFilter("SSH private keys", "id_*;*.pem;*.key").
		PromptForSingleSelection()
}

func (s *AppService) SelectBackupDirectory() (string, error) {
	return application.Get().Dialog.OpenFile().
		SetTitle("Выберите папку хранения резервных копий").
		CanChooseFiles(false).
		CanChooseDirectories(true).
		PromptForSingleSelection()
}

func (s *AppService) TestConnection(input model.ServerInput) (model.ConnectionResult, error) {
	if err := validateServerInput(input, false); err != nil {
		return model.ConnectionResult{}, err
	}

	cfg, err := s.sshConfig(input)
	if err != nil {
		return model.ConnectionResult{}, err
	}

	client, fingerprint, err := sshclient.Dial(cfg)
	if err != nil {
		var hostKeyErr *sshclient.HostKeyError
		if errors.As(err, &hostKeyErr) {
			return model.ConnectionResult{
				NeedsTrust:         !hostKeyErr.Changed,
				HostKeyChanged:     hostKeyErr.Changed,
				HostKeyFingerprint: hostKeyErr.Fingerprint,
				Message:            hostKeyErr.Error(),
			}, nil
		}
		return model.ConnectionResult{}, err
	}
	defer client.Close()

	info, err := client.Inspect()
	if err != nil {
		return model.ConnectionResult{}, err
	}
	checkCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	resticInstalled, resticVersion, resticPath, resticErr := inspectRemoteRestic(checkCtx, client, info)
	reverseForwardAvailable, reverseForwardErr := checkReverseForward(checkCtx, client)
	home, homeErr := client.RunCommand(checkCtx, "printf '%s\\n' \"$HOME\"")
	sftpAvailable := false
	var sftpErr error
	if homeErr != nil {
		sftpErr = homeErr
	} else {
		sftpAvailable, sftpErr = checkSFTP(checkCtx, client, strings.TrimSpace(home))
	}
	message := "SSH connection verified"
	if resticInstalled {
		message += "; Restic " + restic.BundledVersion() + " is ready"
	} else if resticErr != nil {
		message += "; Restic check: " + resticErr.Error()
	} else {
		message += "; Restic " + restic.BundledVersion() + " must be installed before creating a profile"
	}
	if reverseForwardErr != nil {
		message += "; reverse SSH forwarding unavailable: " + reverseForwardErr.Error()
	}
	if sftpErr != nil {
		message += "; SFTP unavailable: " + sftpErr.Error()
	}

	return model.ConnectionResult{
		Connected:          true,
		HostKeyFingerprint: fingerprint,
		Hostname:           info.Hostname,
		OperatingSystem:    info.OS,
		Architecture:       info.Arch,
		UID:                info.UID,
		ResticInstalled:    resticInstalled,
		ResticVersion:      resticVersion,
		ResticPath:              resticPath,
		ReverseForwardAvailable: reverseForwardAvailable,
		SFTPAvailable:           sftpAvailable,
		Message:                 message,
	}, nil
}


func (s *AppService) InstallServerRestic(input model.ServerInput) (model.ConnectionResult, error) {
	if err := validateServerInput(input, false); err != nil {
		return model.ConnectionResult{}, err
	}
	cfg, err := s.sshConfig(input)
	if err != nil {
		return model.ConnectionResult{}, err
	}
	remote, fingerprint, err := sshclient.Dial(cfg)
	if err != nil {
		return model.ConnectionResult{}, err
	}
	defer remote.Close()

	info, err := remote.Inspect()
	if err != nil {
		return model.ConnectionResult{}, err
	}
	if !strings.EqualFold(info.OS, "Linux") {
		return model.ConnectionResult{}, fmt.Errorf("VPS Backup currently installs its managed Restic binary on Linux servers only")
	}
	architecture, err := remoteResticArchitecture(info.Arch)
	if err != nil {
		return model.ConnectionResult{}, err
	}
	binary, err := restic.RemoteLinuxBinaryPath(architecture)
	if err != nil {
		return model.ConnectionResult{}, err
	}
	data, err := os.ReadFile(binary)
	if err != nil {
		return model.ConnectionResult{}, fmt.Errorf("read bundled Restic binary: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	home, err := remote.RunCommand(ctx, "printf '%s\\n' \"$HOME\"")
	if err != nil {
		return model.ConnectionResult{}, fmt.Errorf("resolve source server home directory: %w", err)
	}
	home = strings.TrimSpace(home)
	remotePath, err := serverResticPath(home, info.Arch)
	if err != nil {
		return model.ConnectionResult{}, err
	}
	remoteDirectory := path.Dir(remotePath)
	if _, err := remote.RunCommand(ctx, "umask 077; mkdir -p -- "+quoteRemoteShell(remoteDirectory)+" && chmod 700 -- "+quoteRemoteShell(remoteDirectory)); err != nil {
		return model.ConnectionResult{}, fmt.Errorf("prepare Restic installation directory: %w", err)
	}
	if err := remote.UploadFile(ctx, remotePath, data, 0700); err != nil {
		return model.ConnectionResult{}, fmt.Errorf("upload Restic to source server: %w", err)
	}
	versionOutput, err := remote.RunCommand(ctx, quoteRemoteShell(remotePath)+" version")
	if err != nil || !strings.Contains(versionOutput, "restic "+restic.BundledVersion()) {
		if err != nil {
			return model.ConnectionResult{}, fmt.Errorf("verify Restic installation: %w", err)
		}
		return model.ConnectionResult{}, fmt.Errorf("installed Restic version does not match bundled version %s: %s", restic.BundledVersion(), strings.TrimSpace(versionOutput))
	}
	reverseForwardAvailable, forwardErr := checkReverseForward(ctx, remote)
	sftpAvailable, sftpErr := checkSFTP(ctx, remote, home)
	message := "SSH connection verified; Restic installed successfully"
	if forwardErr != nil {
		message += "; reverse SSH forwarding unavailable: " + forwardErr.Error()
	}
	if sftpErr != nil {
		message += "; SFTP unavailable: " + sftpErr.Error()
	}
	return model.ConnectionResult{
		Connected:               true,
		HostKeyFingerprint:      fingerprint,
		Hostname:                info.Hostname,
		OperatingSystem:         info.OS,
		Architecture:            info.Arch,
		UID:                     info.UID,
		ResticInstalled:         true,
		ResticVersion:           strings.TrimSpace(versionOutput),
		ResticPath:              remotePath,
		ReverseForwardAvailable: reverseForwardAvailable,
		SFTPAvailable:           sftpAvailable,
		Message:                 message,
	}, nil
}


func (s *AppService) CheckServerRequirements(serverID string) error {
	server, err := s.findServer(serverID)
	if err != nil {
		return fmt.Errorf("select a source server: %w", err)
	}
	return s.checkServerResticInstalled(server)
}

func (s *AppService) checkServerResticInstalled(server model.Server) error {
	cfg, err := s.sshConfig(model.ServerInput{
		ID: server.ID, Host: server.Host, Port: server.Port, Username: server.Username,
		AuthMethod: server.AuthMethod, PrivateKeyPath: server.PrivateKeyPath,
		HostKeyFingerprint: server.HostKeyFingerprint,
	})
	if err != nil {
		return err
	}
	remote, _, err := sshclient.Dial(cfg)
	if err != nil {
		return err
	}
	defer remote.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	info, err := remote.Inspect()
	if err != nil {
		return err
	}
	installed, _, _, checkErr := inspectRemoteRestic(ctx, remote, info)
	if checkErr != nil {
		return checkErr
	}
	if !installed {
		return fmt.Errorf("Restic %s is not installed on server %q; install it in the server connection before creating a profile", restic.BundledVersion(), server.Name)
	}
	if _, err := checkReverseForward(ctx, remote); err != nil {
		return fmt.Errorf("SSH reverse port forwarding is required for incremental backups on server %q: %w", server.Name, err)
	}
	home, err := remote.RunCommand(ctx, "printf '%s\\n' \"$HOME\"")
	if err != nil {
		return fmt.Errorf("resolve source server home directory: %w", err)
	}
	if _, err := checkSFTP(ctx, remote, strings.TrimSpace(home)); err != nil {
		return fmt.Errorf("SFTP is required to send temporary Restic credentials on server %q: %w", server.Name, err)
	}
	return nil
}



func checkSFTP(ctx context.Context, remote *sshclient.Client, home string) (bool, error) {
	home = strings.TrimSpace(home)
	if !path.IsAbs(home) || strings.ContainsAny(home, string([]byte{0, 10, 13})) {
		return false, fmt.Errorf("source server returned an invalid home directory")
	}
	directory := path.Join(home, ".cache", "vps-backup", "credentials")
	if _, err := remote.RunCommand(ctx, "umask 077; mkdir -p -- "+quoteRemoteShell(directory)+" && chmod 700 -- "+quoteRemoteShell(directory)); err != nil {
		return false, fmt.Errorf("prepare SFTP test directory: %w", err)
	}
	filename := path.Join(directory, fmt.Sprintf(".sftp-check-%d", time.Now().UnixNano()))
	if err := remote.UploadFile(ctx, filename, []byte("ok"), 0600); err != nil {
		return false, err
	}
	if err := remote.RemoveFile(filename); err != nil {
		return false, err
	}
	return true, nil
}

func checkReverseForward(ctx context.Context, remote *sshclient.Client) (bool, error) {
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return false, fmt.Errorf("reserve local forwarding probe port: %w", err)
	}
	address := probe.Addr().String()
	forward, err := remote.ForwardLocal(ctx, address)
	_ = probe.Close()
	if err != nil {
		return false, err
	}
	if err := forward.Close(); err != nil {
		return false, err
	}
	return true, nil
}

func inspectRemoteRestic(ctx context.Context, remote *sshclient.Client, info sshclient.ServerInfo) (bool, string, string, error) {
	if !strings.EqualFold(info.OS, "Linux") {
		return false, "", "", fmt.Errorf("incremental file backup currently requires a Linux source server")
	}
	home, err := remote.RunCommand(ctx, "printf '%s\\n' \"$HOME\"")
	if err != nil {
		return false, "", "", fmt.Errorf("resolve source server home directory: %w", err)
	}
	remotePath, err := serverResticPath(strings.TrimSpace(home), info.Arch)
	if err != nil {
		return false, "", "", err
	}
	output, err := remote.RunCommand(ctx, "if [ -x "+quoteRemoteShell(remotePath)+" ]; then "+quoteRemoteShell(remotePath)+" version; else printf 'missing\\n'; fi")
	if err != nil {
		return false, "", remotePath, fmt.Errorf("check managed Restic installation: %w", err)
	}
	version := strings.TrimSpace(output)
	if !strings.Contains(version, "restic "+restic.BundledVersion()) {
		return false, version, remotePath, nil
	}
	return true, version, remotePath, nil
}

func remoteResticArchitecture(value string) (string, error) {
	switch strings.TrimSpace(value) {
	case "x86_64", "amd64":
		return "amd64", nil
	case "aarch64", "arm64":
		return "arm64", nil
	default:
		return "", fmt.Errorf("VPS Backup Restic installation does not support Linux architecture %q", value)
	}
}

func (s *AppService) SaveServer(input model.ServerInput) (model.Server, error) {
	if err := validateServerInput(input, true); err != nil {
		return model.Server{}, err
	}

	if input.ID == "" {
		input.ID = uuid.NewString()
	}
	if input.Port == 0 {
		input.Port = 22
	}

	var previous *model.Server
	for _, existing := range s.store.Snapshot().Servers {
		if existing.ID == input.ID {
			copy := existing
			previous = &copy
			break
		}
	}

	switch input.AuthMethod {
	case model.AuthPassword:
		if input.Password != "" {
			if err := s.vault.Set(input.ID, "password", input.Password); err != nil {
				return model.Server{}, err
			}
		} else if _, err := s.vault.Get(input.ID, "password"); err != nil {
			return model.Server{}, fmt.Errorf("SSH password is not saved: %w", err)
		}
	case model.AuthPrivateKey:
		expandedPath, err := expandUserPath(input.PrivateKeyPath)
		if err != nil {
			return model.Server{}, err
		}
		absolutePath, err := filepath.Abs(expandedPath)
		if err != nil {
			return model.Server{}, fmt.Errorf("resolve private key path: %w", err)
		}
		info, err := os.Stat(absolutePath)
		if err != nil {
			return model.Server{}, fmt.Errorf("check private key: %w", err)
		}
		if !info.Mode().IsRegular() {
			return model.Server{}, fmt.Errorf("private key path is not a regular file")
		}
		input.PrivateKeyPath = absolutePath

		if input.KeyPassphrase != "" {
			if err := s.vault.Set(input.ID, "key-passphrase", input.KeyPassphrase); err != nil {
				return model.Server{}, err
			}
		} else if previous != nil && previous.PrivateKeyPath != absolutePath {
			if err := s.vault.Delete(input.ID, "key-passphrase"); err != nil {
				return model.Server{}, err
			}
		}
	}

	if previous != nil {
		if input.AuthMethod == model.AuthPassword && previous.AuthMethod == model.AuthPrivateKey {
			if err := s.vault.Delete(input.ID, "key-passphrase"); err != nil {
				return model.Server{}, err
			}
		}
		if input.AuthMethod == model.AuthPrivateKey && previous.AuthMethod == model.AuthPassword {
			if err := s.vault.Delete(input.ID, "password"); err != nil {
				return model.Server{}, err
			}
		}
	}

	now := time.Now().UTC()
	createdAt := now
	if previous != nil {
		createdAt = previous.CreatedAt
	}

	server := model.Server{
		ID:                 input.ID,
		Name:               strings.TrimSpace(input.Name),
		Host:               strings.TrimSpace(input.Host),
		Port:               input.Port,
		Username:           strings.TrimSpace(input.Username),
		AuthMethod:         input.AuthMethod,
		PrivateKeyPath:     input.PrivateKeyPath,
		HostKeyFingerprint: strings.TrimSpace(input.HostKeyFingerprint),
		CreatedAt:          createdAt,
		UpdatedAt:          now,
	}
	if err := s.store.UpsertServer(server); err != nil {
		return model.Server{}, err
	}
	return server, nil
}

func (s *AppService) DeleteServer(id string) error {
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("server ID is required")
	}
	for _, profile := range s.store.Snapshot().Profiles {
		if profile.ServerID == id {
			return fmt.Errorf("server is used by profile %q", profile.Name)
		}
	}
	if err := s.store.DeleteServer(id); err != nil {
		return err
	}
	if err := s.vault.Delete(id, "password"); err != nil {
		return err
	}
	if err := s.vault.Delete(id, "key-passphrase"); err != nil {
		return err
	}
	return nil
}

func (s *AppService) ListRemoteDirectory(serverID, remotePath string) ([]model.RemoteEntry, error) {
	var server *model.Server
	for _, item := range s.store.Snapshot().Servers {
		if item.ID == serverID {
			copy := item
			server = &copy
			break
		}
	}
	if server == nil {
		return nil, fmt.Errorf("server %q not found", serverID)
	}

	input := model.ServerInput{
		ID:                 server.ID,
		Host:               server.Host,
		Port:               server.Port,
		Username:           server.Username,
		AuthMethod:         server.AuthMethod,
		PrivateKeyPath:     server.PrivateKeyPath,
		HostKeyFingerprint: server.HostKeyFingerprint,
	}
	cfg, err := s.sshConfig(input)
	if err != nil {
		return nil, err
	}
	client, _, err := sshclient.Dial(cfg)
	if err != nil {
		return nil, err
	}
	defer client.Close()

	entries, err := client.ListDir(remotePath)
	if err != nil {
		return nil, err
	}

	result := make([]model.RemoteEntry, 0, len(entries))
	for _, entry := range entries {
		result = append(result, model.RemoteEntry{
			Name:       entry.Name,
			Path:       entry.Path,
			IsDir:      entry.IsDir,
			IsSymlink:  entry.IsSymlink,
			Size:       entry.Size,
			Mode:       entry.Mode,
			ModifiedAt: entry.ModifiedAt,
		})
	}
	return result, nil
}

func (s *AppService) SaveProfile(input model.Profile) (model.Profile, error) {
	input.ServerID = strings.TrimSpace(input.ServerID)
	if input.Retention.Enabled {
		if _, err := retentionArgs(input.Retention); err != nil { return model.Profile{}, fmt.Errorf("invalid retention policy: %w", err) }
	}
	if input.Schedule.Enabled {
		if _, err := time.Parse("15:04", input.Schedule.Time); err != nil { return model.Profile{}, fmt.Errorf("schedule time must use HH:MM format") }
		switch input.Schedule.Frequency {
		case "daily", "weekdays", "three-times-weekly":
		case "weekly":
			if input.Schedule.Weekday < 0 || input.Schedule.Weekday > 6 { return model.Profile{}, fmt.Errorf("schedule weekday must be between 0 and 6") }
		case "monthly":
			if input.Schedule.DayOfMonth < 1 || input.Schedule.DayOfMonth > 28 { return model.Profile{}, fmt.Errorf("schedule day must be between 1 and 28") }
		case "interval":
			if input.Schedule.IntervalMinutes < 15 || input.Schedule.IntervalMinutes > 10080 { return model.Profile{}, fmt.Errorf("schedule interval must be between 15 minutes and 7 days") }
			if input.Schedule.StartAt.IsZero() { input.Schedule.StartAt = time.Now().UTC() }
		default:
			return model.Profile{}, fmt.Errorf("unsupported schedule frequency %q", input.Schedule.Frequency)
		}
		if input.Schedule.Timezone == "" { input.Schedule.Timezone = "Local" }
		if input.Schedule.Timezone != "Local" {
			if _, err := time.LoadLocation(input.Schedule.Timezone); err != nil { return model.Profile{}, fmt.Errorf("invalid schedule timezone: %w", err) }
		}
	}
	if _, err := s.findServer(input.ServerID); err != nil {
		return model.Profile{}, fmt.Errorf("select a source server: %w", err)
	}
	for _, existing := range s.store.Snapshot().Profiles {
		if existing.ID == input.ID && existing.ServerID != "" && existing.ServerID != input.ServerID {
			return model.Profile{}, fmt.Errorf("profile source server cannot be changed; create another profile")
		}
	}
	if len(input.Items) == 0 {
		return model.Profile{}, fmt.Errorf("add at least one backup item")
	}
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" {
		return model.Profile{}, fmt.Errorf("profile name is required")
	}
	if input.Preset == "" {
		input.Preset = model.ProfilePresetCustom
	}
	if !validProfilePreset(input.Preset) {
		return model.Profile{}, fmt.Errorf("unsupported profile preset %q", input.Preset)
	}

	targets := make([]string, 0, len(input.Targets))
	seenTargets := make(map[string]struct{}, len(input.Targets))
	for _, item := range input.Targets {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if !validBackupTarget(item) {
			return model.Profile{}, fmt.Errorf("unsupported backup target %q", item)
		}
		if _, ok := seenTargets[item]; ok {
			continue
		}
		seenTargets[item] = struct{}{}
		targets = append(targets, item)
	}
	items, err := normalizeBackupItems(input.Items)
	if err != nil {
		return model.Profile{}, err
	}
	input.Items = items
	if len(items) > 0 {
		targets = backupTargets(items)
		input.IncludePaths = make([]string, 0)
		for _, item := range items {
			if item.Type == model.BackupItemFiles {
				input.IncludePaths = append(input.IncludePaths, item.SourcePath)
			}
		}
	}
	if len(targets) == 0 {
		return model.Profile{}, fmt.Errorf("add at least one backup item")
	}

	input.Targets = targets

	storagePath := strings.TrimSpace(input.StoragePath)
	if storagePath == "" {
		return model.Profile{}, fmt.Errorf("backup storage directory is required")
	}
	absoluteStoragePath, err := filepath.Abs(storagePath)
	if err != nil {
		return model.Profile{}, fmt.Errorf("resolve backup storage directory: %w", err)
	}
	storageInfo, err := os.Stat(absoluteStoragePath)
	if err != nil {
		return model.Profile{}, fmt.Errorf("check backup storage directory: %w", err)
	}
	if !storageInfo.IsDir() {
		return model.Profile{}, fmt.Errorf("backup storage path is not a directory")
	}
	for _, existing := range s.store.Snapshot().Profiles {
		if existing.ID == input.ID || strings.TrimSpace(existing.StoragePath) == "" {
			continue
		}
		if storagePathsOverlap(existing.StoragePath, absoluteStoragePath) {
			return model.Profile{}, fmt.Errorf("backup storage directory overlaps the directory assigned to profile %q", existing.Name)
		}
		existingInfo, statErr := os.Stat(existing.StoragePath)
		if statErr == nil && os.SameFile(storageInfo, existingInfo) {
			return model.Profile{}, fmt.Errorf("backup storage directory is already assigned to profile %q", existing.Name)
		}
	}
	input.StoragePath = filepath.Clean(absoluteStoragePath)

	paths := make([]string, 0, len(input.IncludePaths))
	seen := make(map[string]struct{}, len(input.IncludePaths))
	for _, item := range input.IncludePaths {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if !path.IsAbs(item) {
			return model.Profile{}, fmt.Errorf("profile path must be absolute: %s", item)
		}
		item = path.Clean(item)
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		paths = append(paths, item)
	}
	input.IncludePaths = paths

	excludes := make([]string, 0, len(input.ExcludePatterns))
	for _, item := range input.ExcludePatterns {
		item = strings.TrimSpace(item)
		if item != "" {
			excludes = append(excludes, item)
		}
	}
	input.ExcludePatterns = excludes

	now := time.Now().UTC()
	if input.ID == "" {
		input.ID = uuid.NewString()
		input.CreatedAt = now
	} else {
		for _, existing := range s.store.Snapshot().Profiles {
			if existing.ID == input.ID {
				input.CreatedAt = existing.CreatedAt
				break
			}
		}
		if input.CreatedAt.IsZero() {
			input.CreatedAt = now
		}
	}
	input.UpdatedAt = now

	if err := s.store.UpsertProfile(input); err != nil {
		return model.Profile{}, err
	}
	return input, nil
}

func (s *AppService) DeleteProfile(id string) error {
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("profile ID is required")
	}
	if err := s.store.DeleteProfile(id); err != nil {
		return err
	}
	if err := s.vault.Delete(id, resticPasswordSecret); err != nil {
		return fmt.Errorf("profile was deleted, but its saved Restic password could not be removed: %w", err)
	}
	return nil
}

func sameStoragePath(left, right string) bool {
	left = filepath.Clean(left)
	right = filepath.Clean(right)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(left, right)
	}
	return left == right
}

func storagePathsOverlap(left, right string) bool {
	if sameStoragePath(left, right) {
		return true
	}
	left = filepath.Clean(left)
	right = filepath.Clean(right)
	within := func(parent, child string) bool {
		relative, err := filepath.Rel(parent, child)
		if err != nil {
			return false
		}
		if runtime.GOOS == "windows" {
			relative = strings.ToLower(relative)
		}
		return relative == "." || (relative != ".." && !strings.HasPrefix(relative, ".."+string(os.PathSeparator)))
	}
	return within(left, right) || within(right, left)
}

func normalizeBackupItems(items []model.BackupItem) ([]model.BackupItem, error) {
	result := make([]model.BackupItem, 0, len(items))
	seenIDs := make(map[string]struct{}, len(items))

	for i, item := range items {
		item.ID = strings.TrimSpace(item.ID)
		if item.ID == "" {
			item.ID = uuid.NewString()
		}
		if _, exists := seenIDs[item.ID]; exists {
			return nil, fmt.Errorf("duplicate backup item ID %q", item.ID)
		}
		seenIDs[item.ID] = struct{}{}

		item.Name = strings.TrimSpace(item.Name)
		switch item.Type {
		case model.BackupItemFiles:
			sourcePath := strings.TrimSpace(item.SourcePath)
			if !path.IsAbs(sourcePath) {
				return nil, fmt.Errorf("backup item %d source path must be absolute", i+1)
			}
			item.SourcePath = path.Clean(sourcePath)
			restorePath := strings.TrimSpace(item.RestorePath)
			if restorePath == "" {
				restorePath = item.SourcePath
			}
			if !path.IsAbs(restorePath) {
				return nil, fmt.Errorf("backup item %d restore path must be absolute", i+1)
			}
			item.RestorePath = path.Clean(restorePath)
			if item.Name == "" {
				item.Name = item.SourcePath
			}
			item.DatabaseEngine = ""
			item.DatabaseName = ""
			item.RestoreDatabaseName = ""
			item.SystemComponent = ""

		case model.BackupItemDatabase:
			if item.DatabaseEngine == "" {
				item.DatabaseEngine = model.DatabaseEngineAuto
			}
			if !validDatabaseEngine(item.DatabaseEngine) {
				return nil, fmt.Errorf("backup item %d has unsupported database engine %q", i+1, item.DatabaseEngine)
			}
			item.DatabaseName = strings.TrimSpace(item.DatabaseName)
			if item.DatabaseName == "" {
				return nil, fmt.Errorf("backup item %d database name is required", i+1)
			}
			item.RestoreDatabaseName = strings.TrimSpace(item.RestoreDatabaseName)
			if item.RestoreDatabaseName == "" {
				item.RestoreDatabaseName = item.DatabaseName
			}
			if item.DatabaseName == "*" && item.RestoreDatabaseName != "*" {
				return nil, fmt.Errorf("backup item %d must preserve source database names when backing up all databases", i+1)
			}
			if strings.ContainsAny(item.DatabaseName+item.RestoreDatabaseName, "\x00\r\n") {
				return nil, fmt.Errorf("backup item %d database names contain invalid characters", i+1)
			}
			if item.Name == "" {
				item.Name = item.DatabaseName
			}
			item.SourcePath = ""
			item.RestorePath = ""
			item.SystemComponent = ""

		case model.BackupItemSystem:
			if !validSystemComponent(item.SystemComponent) {
				return nil, fmt.Errorf("backup item %d has unsupported system component %q", i+1, item.SystemComponent)
			}
			if item.Name == "" {
				item.Name = systemComponentName(item.SystemComponent)
			}
			item.SourcePath = ""
			item.RestorePath = ""
			item.DatabaseEngine = ""
			item.DatabaseName = ""
			item.RestoreDatabaseName = ""

		default:
			return nil, fmt.Errorf("backup item %d has unsupported type %q", i+1, item.Type)
		}
		result = append(result, item)
	}
	return result, nil
}

func validDatabaseEngine(engine string) bool {
	switch engine {
	case model.DatabaseEngineAuto, model.DatabaseEngineMySQL, model.DatabaseEngineMariaDB, model.DatabaseEnginePostgreSQL:
		return true
	default:
		return false
	}
}

func validSystemComponent(component string) bool {
	switch component {
	case model.SystemComponentOpenGoPanel,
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
		model.SystemComponentFirewall:
		return true
	default:
		return false
	}
}

func backupTargets(items []model.BackupItem) []string {
	targets := make([]string, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	add := func(target string) {
		if _, exists := seen[target]; exists {
			return
		}
		seen[target] = struct{}{}
		targets = append(targets, target)
	}
	for _, item := range items {
		switch item.Type {
		case model.BackupItemFiles:
			add(model.BackupTargetFiles)
		case model.BackupItemDatabase:
			add(model.BackupTargetDatabases)
		case model.BackupItemSystem:
			switch item.SystemComponent {
			case model.SystemComponentOpenGoPanel:
				add(model.BackupTargetOpenGoPanel)
			case model.SystemComponentApplications:
				add(model.BackupTargetApplications)
			case model.SystemComponentUsers:
				add(model.BackupTargetUsers)
			case model.SystemComponentDocker:
				add(model.BackupTargetDocker)
			case model.SystemComponentCaddy, model.SystemComponentNginx:
				add(model.BackupTargetWebServer)
			case model.SystemComponentServerFiles:
				add(model.BackupTargetFiles)
			default:
				add(model.BackupTargetSystem)
			}
		}
	}
	return targets
}

func validBackupTarget(target string) bool {
	switch target {
	case model.BackupTargetApplications,
		model.BackupTargetDatabases,
		model.BackupTargetUsers,
		model.BackupTargetSystem,
		model.BackupTargetDocker,
		model.BackupTargetWebServer,
		model.BackupTargetOpenGoPanel,
		model.BackupTargetFiles:
		return true
	default:
		return false
	}
}

func validProfilePreset(preset string) bool {
	switch preset {
	case model.ProfilePresetCustom,
		model.ProfilePresetFullVPS,
		model.ProfilePresetOpenGoPanel,
		model.ProfilePresetWebStack,
		model.ProfilePresetDatabases,
		model.ProfilePresetFiles:
		return true
	default:
		return false
	}
}

func (s *AppService) sshConfig(input model.ServerInput) (sshclient.Config, error) {
	password := input.Password
	keyPassphrase := input.KeyPassphrase

	switch input.AuthMethod {
	case model.AuthPassword:
		if password == "" && input.ID != "" {
			value, err := s.vault.Get(input.ID, "password")
			if err != nil {
				return sshclient.Config{}, fmt.Errorf("get saved SSH password: %w", err)
			}
			password = value
		}
	case model.AuthPrivateKey:
		if keyPassphrase == "" && input.ID != "" {
			value, err := s.vault.Get(input.ID, "key-passphrase")
			if err == nil {
				keyPassphrase = value
			}
		}
	default:
		return sshclient.Config{}, fmt.Errorf("unsupported SSH authentication method %q", input.AuthMethod)
	}

	privateKeyPath := input.PrivateKeyPath
	if privateKeyPath != "" {
		var err error
		privateKeyPath, err = expandUserPath(privateKeyPath)
		if err != nil {
			return sshclient.Config{}, err
		}
	}

	return sshclient.Config{
		Host:               strings.TrimSpace(input.Host),
		Port:               input.Port,
		Username:           strings.TrimSpace(input.Username),
		AuthMethod:         input.AuthMethod,
		Password:           password,
		PrivateKeyPath:     privateKeyPath,
		KeyPassphrase:      keyPassphrase,
		HostKeyFingerprint: strings.TrimSpace(input.HostKeyFingerprint),
	}, nil
}

func expandUserPath(value string) (string, error) {
	if value == "~" || strings.HasPrefix(value, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("resolve user home directory: %w", err)
		}
		value = filepath.Join(home, filepath.FromSlash(strings.TrimLeft(value[1:], "/")))
	}
	return filepath.Clean(value), nil
}

func validateServerInput(input model.ServerInput, requireFingerprint bool) error {
	if strings.TrimSpace(input.Name) == "" {
		return fmt.Errorf("server name is required")
	}
	if strings.TrimSpace(input.Host) == "" || strings.Contains(input.Host, "://") {
		return fmt.Errorf("enter a hostname or IP address without a scheme")
	}
	if input.Port < 0 || input.Port > 65535 {
		return fmt.Errorf("SSH port must be between 1 and 65535")
	}
	if strings.TrimSpace(input.Username) == "" {
		return fmt.Errorf("SSH username is required")
	}
	if input.AuthMethod != model.AuthPassword && input.AuthMethod != model.AuthPrivateKey {
		return fmt.Errorf("select password or SSH key authentication")
	}
	if input.AuthMethod == model.AuthPrivateKey && strings.TrimSpace(input.PrivateKeyPath) == "" {
		return fmt.Errorf("select an SSH private key")
	}
	if requireFingerprint && !strings.HasPrefix(strings.TrimSpace(input.HostKeyFingerprint), "SHA256:") {
		return fmt.Errorf("verify and trust the SSH host key before saving this server")
	}
	return nil
}

func (s *AppService) DiscoverBackupItems(serverID string) (model.BackupDiscovery, error) {
	result := model.BackupDiscovery{Items: []model.BackupItem{}, Warnings: []string{}}
	server, err := s.findServer(serverID)
	if err != nil { return result, err }
	cfg, err := s.sshConfig(model.ServerInput{
		ID: server.ID, Host: server.Host, Port: server.Port, Username: server.Username,
		AuthMethod: server.AuthMethod, PrivateKeyPath: server.PrivateKeyPath,
		HostKeyFingerprint: server.HostKeyFingerprint,
	})
	if err != nil { return result, err }
	remote, _, err := sshclient.Dial(cfg)
	if err != nil { return result, err }
	defer remote.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	mysqlEngineOutput, mysqlEngineErr := remote.RunCommand(ctx,
		"if command -v mariadb >/dev/null 2>&1; then printf 'mariadb\\n'; " +
			"elif command -v mysql >/dev/null 2>&1; then if mysql --version 2>&1 | grep -qi mariadb; then printf 'mariadb\\n'; else printf 'mysql\\n'; fi; fi")
	if mysqlEngineErr != nil {
		result.Warnings = append(result.Warnings, "MySQL/MariaDB: "+mysqlEngineErr.Error())
	} else if engine := strings.TrimSpace(mysqlEngineOutput); engine == model.DatabaseEngineMySQL || engine == model.DatabaseEngineMariaDB {
		command, buildErr := backup.BuildDatabaseListCommand(engine)
		if buildErr != nil { return result, buildErr }
		output, runErr := remote.RunCommand(ctx, command)
		if runErr != nil { result.Warnings = append(result.Warnings, engine+": "+runErr.Error()) } else if names, available := backup.ParseDatabaseList(output); available {
			for _, name := range names {
				result.Items = append(result.Items, model.BackupItem{
					Type: model.BackupItemDatabase, Name: name, DatabaseEngine: engine,
					DatabaseName: name, RestoreDatabaseName: name,
				})
			}
		}
	}

	pgCommand, err := backup.BuildDatabaseListCommand(model.DatabaseEnginePostgreSQL)
	if err != nil { return result, err }
	pgOutput, pgErr := remote.RunCommand(ctx, pgCommand)
	if pgErr != nil {
		result.Warnings = append(result.Warnings, "PostgreSQL: "+pgErr.Error())
	} else if names, available := backup.ParseDatabaseList(pgOutput); available {
		for _, name := range names {
			result.Items = append(result.Items, model.BackupItem{
				Type: model.BackupItemDatabase, Name: name, DatabaseEngine: model.DatabaseEnginePostgreSQL,
				DatabaseName: name, RestoreDatabaseName: name,
			})
		}
	}

	uid, err := remote.RunCommand(ctx, "id -u")
	if err != nil { return result, err }
	if strings.TrimSpace(uid) != "0" {
		result.Warnings = append(result.Warnings, "Для обнаружения системных компонентов требуется SSH-подключение root.")
		return result, nil
	}

	seenComponents := make(map[string]struct{})
	for _, preset := range s.GetProfileOptions().Presets {
		if preset.ID != model.ProfilePresetFullVPS && preset.ID != model.ProfilePresetOpenGoPanel { continue }
		for _, item := range preset.Items {
			if item.Type != model.BackupItemSystem { continue }
			if _, exists := seenComponents[item.SystemComponent]; exists { continue }
			seenComponents[item.SystemComponent] = struct{}{}
			command, buildErr := backup.BuildSystemComponentCheckCommand(item.SystemComponent)
			if buildErr != nil { return result, buildErr }
			output, runErr := remote.RunCommand(ctx, command)
			if runErr != nil {
				result.Warnings = append(result.Warnings, item.Name+": "+runErr.Error())
				continue
			}
			output = strings.TrimSpace(output)
			if output == "" || output == "missing" { continue }
			item.SourcePath = strings.ReplaceAll(output, "\\n", ", ")
			result.Items = append(result.Items, item)
		}
	}
	return result, nil
}
