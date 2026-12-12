package model

import "time"

const (
	AuthPassword   = "password"
	AuthPrivateKey = "private_key"
)

const (
	BackupTargetApplications = "applications"
	BackupTargetDatabases    = "databases"
	BackupTargetUsers        = "users"
	BackupTargetSystem       = "system"
	BackupTargetDocker       = "docker"
	BackupTargetWebServer    = "web_server"
	BackupTargetOpenGoPanel  = "open_go_panel"
	BackupTargetFiles        = "files"
)

const (
	ProfilePresetCustom      = "custom"
	ProfilePresetFullVPS     = "full_vps"
	ProfilePresetOpenGoPanel = "open_go_panel"
	ProfilePresetWebStack    = "web_stack"
	ProfilePresetDatabases   = "databases_only"
	ProfilePresetFiles       = "files_only"
)

const (
	BackupItemFiles    = "files"
	BackupItemDatabase = "database"
	BackupItemSystem   = "system"
)

const (
	DatabaseEngineAuto       = "auto"
	DatabaseEngineMySQL      = "mysql"
	DatabaseEngineMariaDB    = "mariadb"
	DatabaseEnginePostgreSQL = "postgresql"
)

const (
	SystemComponentOpenGoPanel = "open_go_panel"
	SystemComponentApplications = "applications"
	SystemComponentServerFiles  = "server_files"
	SystemComponentCaddy        = "caddy"
	SystemComponentNginx        = "nginx"
	SystemComponentUsers        = "users"
	SystemComponentSystem       = "system"
	SystemComponentSystemd      = "systemd"
	SystemComponentCron         = "cron"
	SystemComponentDocker       = "docker"
	SystemComponentSSH          = "ssh"
	SystemComponentFirewall     = "firewall"
)

type Server struct {
	ID                 string    `json:"id"`
	Name               string    `json:"name"`
	Host               string    `json:"host"`
	Port               int       `json:"port"`
	Username           string    `json:"username"`
	AuthMethod         string    `json:"authMethod"`
	PrivateKeyPath     string    `json:"privateKeyPath,omitempty"`
	HostKeyFingerprint string    `json:"hostKeyFingerprint"`
	CreatedAt          time.Time `json:"createdAt"`
	UpdatedAt          time.Time `json:"updatedAt"`
}

// ServerInput carries credentials only for the duration of a service call.
// Secrets are persisted in the operating system keyring, not in config.json.
type ServerInput struct {
	ID                 string `json:"id,omitempty"`
	Name               string `json:"name"`
	Host               string `json:"host"`
	Port               int    `json:"port"`
	Username           string `json:"username"`
	AuthMethod         string `json:"authMethod"`
	PrivateKeyPath     string `json:"privateKeyPath,omitempty"`
	Password           string `json:"password,omitempty"`
	KeyPassphrase      string `json:"keyPassphrase,omitempty"`
	HostKeyFingerprint string `json:"hostKeyFingerprint,omitempty"`
}

type ConnectionResult struct {
	Connected          bool   `json:"connected"`
	NeedsTrust         bool   `json:"needsTrust"`
	HostKeyChanged     bool   `json:"hostKeyChanged"`
	HostKeyFingerprint string `json:"hostKeyFingerprint,omitempty"`
	Hostname           string `json:"hostname,omitempty"`
	OperatingSystem    string `json:"operatingSystem,omitempty"`
	Architecture       string `json:"architecture,omitempty"`
	UID                string `json:"uid,omitempty"`
	ResticInstalled    bool   `json:"resticInstalled"`
	ResticVersion      string `json:"resticVersion,omitempty"`
	ResticPath         string `json:"resticPath,omitempty"`
	ReverseForwardAvailable bool `json:"reverseForwardAvailable"`
	SFTPAvailable           bool `json:"sftpAvailable"`
	Message            string `json:"message"`
}

type RemoteEntry struct {
	Name       string    `json:"name"`
	Path       string    `json:"path"`
	IsDir      bool      `json:"isDir"`
	IsSymlink  bool      `json:"isSymlink"`
	Size       int64     `json:"size"`
	Mode       string    `json:"mode"`
	ModifiedAt time.Time `json:"modifiedAt"`
}

type Profile struct {
	ServerID string `json:"serverId"`
	Retention RetentionPolicy `json:"retention"`
	Schedule BackupSchedule `json:"schedule"`
	ID              string       `json:"id"`
	Name            string       `json:"name"`
	Description     string       `json:"description,omitempty"`
	Preset          string       `json:"preset"`
	Targets         []string     `json:"targets"`
	Items           []BackupItem `json:"items"`
	IncludePaths    []string     `json:"includePaths,omitempty"`
	ExcludePatterns []string     `json:"excludePatterns"`
	StoragePath     string       `json:"storagePath"`
	CreatedAt       time.Time    `json:"createdAt"`
	UpdatedAt       time.Time    `json:"updatedAt"`
}

// BackupItem describes one independently restorable source in a profile.
type BackupItem struct {
	ID                   string `json:"id"`
	Name                 string `json:"name"`
	Type                 string `json:"type"`
	SourcePath           string `json:"sourcePath,omitempty"`
	RestorePath          string `json:"restorePath,omitempty"`
	DatabaseEngine       string `json:"databaseEngine,omitempty"`
	DatabaseName         string `json:"databaseName,omitempty"`
	RestoreDatabaseName  string `json:"restoreDatabaseName,omitempty"`
	SystemComponent      string `json:"systemComponent,omitempty"`
}

type BackupTarget struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

type ProfilePreset struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Description string       `json:"description"`
	Targets     []string     `json:"targets"`
	Items       []BackupItem `json:"items"`
}

type ProfileOptions struct {
	Targets []BackupTarget  `json:"targets"`
	Presets []ProfilePreset `json:"presets"`
}

type ProfileRepositoryStatus struct {
	ProfileID      string `json:"profileId"`
	RepositoryPath string `json:"repositoryPath"`
	ResticVersion  string `json:"resticVersion"`
	Initialized    bool   `json:"initialized"`
	PasswordStored bool   `json:"passwordStored"`
	Unlocked       bool   `json:"unlocked"`
	Busy           bool   `json:"busy"`
	Message        string `json:"message,omitempty"`
	SnapshotCount  int    `json:"snapshotCount"`
}

type BackupSnapshot struct {
	ID         string    `json:"id"`
	ShortID    string    `json:"shortId"`
	Time       time.Time `json:"time"`
	Hostname   string    `json:"hostname"`
	ServerName string    `json:"serverName"`
	Username   string    `json:"username"`
	Tags       []string  `json:"tags"`
	Paths      []string  `json:"paths"`
}

type BackupMetrics struct {
 ProcessedBytes int64 `json:"processedBytes"`
 Files int64 `json:"files"`
 AddedBytes int64 `json:"addedBytes"`
 PackedBytes int64 `json:"packedBytes"`
}

type BackupItemResult struct {
 Kind string `json:"kind"`
 SourcePath string `json:"sourcePath,omitempty"`
 Metrics *BackupMetrics `json:"metrics,omitempty"`
 DurationMillis int64 `json:"durationMillis"`
 Reused bool `json:"reused"`
	ItemID          string `json:"itemId"`
	Name            string `json:"name"`
	Type            string `json:"type"`
	SystemComponent string `json:"systemComponent,omitempty"`
	DatabaseName    string `json:"databaseName,omitempty"`
	Engine          string `json:"engine,omitempty"`
	SnapshotID      string `json:"snapshotId"`
}

type BackupRunResult struct {
	RunID              string             `json:"runId"`
	ProfileID          string             `json:"profileId"`
	ProfileName        string             `json:"profileName"`
	ServerID           string             `json:"serverId"`
	ServerName         string             `json:"serverName"`
	StartedAt          time.Time          `json:"startedAt"`
	CompletedAt        time.Time          `json:"completedAt"`
	CompletedItems     int                `json:"completedItems"`
	TotalItems         int                `json:"totalItems"`
	ManifestSnapshotID string             `json:"manifestSnapshotId"`
	SkippedItems       []string           `json:"skippedItems,omitempty"`
	RetentionWarning   string             `json:"retentionWarning,omitempty"`
	Items              []BackupItemResult `json:"items"`
}

type RestoreItemResult struct {
 Target string `json:"target,omitempty"`
 Bytes int64 `json:"bytes"`
 DurationMillis int64 `json:"durationMillis"`
	ItemID     string `json:"itemId"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	SnapshotID string `json:"snapshotId"`
}

type RestoreRunResult struct {
	ManifestSnapshotID string              `json:"manifestSnapshotId"`
	ProfileID          string              `json:"profileId"`
	ProfileName        string              `json:"profileName"`
	ServerID           string              `json:"serverId"`
	ServerName         string              `json:"serverName"`
	StartedAt          time.Time           `json:"startedAt"`
	CompletedAt        time.Time           `json:"completedAt"`
	CompletedItems     int                 `json:"completedItems"`
	TotalItems         int                 `json:"totalItems"`
	SkippedItems       []string            `json:"skippedItems,omitempty"`
	Items              []RestoreItemResult `json:"items"`
}

type BackupManifest struct {
	Version         int                  `json:"version"`
	RunID           string               `json:"runId"`
	ProfileID       string               `json:"profileId"`
	ProfileName     string               `json:"profileName"`
	ServerID        string               `json:"serverId"`
	ServerName      string               `json:"serverName"`
	StartedAt       time.Time            `json:"startedAt"`
	CompletedAt     time.Time            `json:"completedAt"`
	ExcludePatterns []string             `json:"excludePatterns,omitempty"`
	Items           []BackupManifestItem `json:"items"`
}

type BackupManifestItem struct {
 Metrics *BackupMetrics `json:"metrics,omitempty"`
 DurationMillis int64 `json:"durationMillis,omitempty"`
	ItemID              string `json:"itemId"`
	Name                string `json:"name"`
	Type                string `json:"type"`
	Kind                string `json:"kind"`
	SourcePath          string `json:"sourcePath,omitempty"`
	RestorePath         string `json:"restorePath,omitempty"`
	Filename            string `json:"filename,omitempty"`
	SourceIsDir         bool   `json:"sourceIsDir,omitempty"`
	SourceFormat        string `json:"sourceFormat,omitempty"`
	SystemComponent     string `json:"systemComponent,omitempty"`
	DatabaseEngine      string `json:"databaseEngine,omitempty"`
	DatabaseName        string `json:"databaseName,omitempty"`
	RestoreDatabaseName string `json:"restoreDatabaseName,omitempty"`
	Skipped             bool   `json:"skipped,omitempty"`
	SkipReason          string `json:"skipReason,omitempty"`
	SnapshotID          string `json:"snapshotId,omitempty"`
}
type AppInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	OS      string `json:"os"`
	Arch    string `json:"arch"`
}

type BackupDiscovery struct {
 Items []BackupItem `json:"items"`
 Warnings []string `json:"warnings"`
}

type BackupProgress struct {
	ProfileID      string `json:"profileId"`
	Stage          string `json:"stage"`
	CurrentItem    string `json:"currentItem,omitempty"`
	CurrentTask    int    `json:"currentTask"`
	Completed      int    `json:"completed"`
	Total          int    `json:"total"`
	Bytes          int64  `json:"bytes"`
	ProcessedBytes int64  `json:"processedBytes"`
	TotalBytes     int64  `json:"totalBytes"`
	AddedBytes     int64  `json:"addedBytes"`
}

type RetentionPolicy struct {
	Enabled bool `json:"enabled"`
	KeepLast int `json:"keepLast"`
	KeepDaily int `json:"keepDaily"`
	KeepWeekly int `json:"keepWeekly"`
	KeepMonthly int `json:"keepMonthly"`
	KeepYearly int `json:"keepYearly"`
}

type BackupSchedule struct {
	Enabled bool `json:"enabled"`
	Frequency string `json:"frequency"`
	IntervalMinutes int `json:"intervalMinutes"`
	StartAt time.Time `json:"startAt,omitempty"`
	Time string `json:"time"`
	Weekday int `json:"weekday"`
	DayOfMonth int `json:"dayOfMonth"`
	Timezone string `json:"timezone"`
}

type PreflightCheck struct {
	Name string `json:"name"`
	Status string `json:"status"`
	Message string `json:"message"`
}

type PreflightReport struct {
	ProfileID string `json:"profileId"`
	ProfileName string `json:"profileName"`
	ServerName string `json:"serverName"`
	CheckedAt time.Time `json:"checkedAt"`
	FreeBytes uint64 `json:"freeBytes"`
	EstimatedBytes uint64 `json:"estimatedBytes"`
	Checks []PreflightCheck `json:"checks"`
	Passed int `json:"passed"`
	Warnings int `json:"warnings"`
	Errors int `json:"errors"`
}

type RetentionPreview struct {
	ProfileID string `json:"profileId"`
	ToRemove []BackupSnapshot `json:"toRemove"`
	ToKeep []BackupSnapshot `json:"toKeep"`
	Output string `json:"output,omitempty"`
}

type RepositoryStats struct {
	ProfileID string `json:"profileId"`
	TotalSizeBytes int64 `json:"totalSizeBytes"`
	TotalFileCount int64 `json:"totalFileCount"`
	SnapshotCount int `json:"snapshotCount"`
}

type OperationLog struct {
 BackupReport *BackupRunResult `json:"backupReport,omitempty"`
 RestoreReport *RestoreRunResult `json:"restoreReport,omitempty"`
	ID string `json:"id"`
	Kind string `json:"kind"`
	ProfileID string `json:"profileId,omitempty"`
	ProfileName string `json:"profileName,omitempty"`
	ServerName string `json:"serverName,omitempty"`
	Status string `json:"status"`
	Message string `json:"message,omitempty"`
	StartedAt time.Time `json:"startedAt"`
	CompletedAt time.Time `json:"completedAt"`
	DurationMillis int64 `json:"durationMillis"`
	Bytes int64 `json:"bytes,omitempty"`
}

type RestoreProgress struct {
	ProfileID string `json:"profileId"`
	Stage string `json:"stage"`
	Completed int `json:"completed"`
	Total int `json:"total"`
	Bytes int64 `json:"bytes"`
}

type RestoreOverride struct {
	ItemID string `json:"itemId"`
	SnapshotID string `json:"snapshotId,omitempty"`
	RestorePath string `json:"restorePath,omitempty"`
	RestoreDatabaseName string `json:"restoreDatabaseName,omitempty"`
}

type RestoreConflict struct {
	ItemID string `json:"itemId"`
	SnapshotID string `json:"snapshotId,omitempty"`
	Name string `json:"name"`
	Target string `json:"target"`
	Status string `json:"status"`
	Message string `json:"message"`
}

type RestoreConflictReport struct {
	ServerName string `json:"serverName"`
	CheckedAt time.Time `json:"checkedAt"`
	Items []RestoreConflict `json:"items"`
	Conflicts int `json:"conflicts"`
	Warnings int `json:"warnings"`
	Errors int `json:"errors"`
}

type BackupCheckpoint struct {
	Fingerprint string `json:"fingerprint"`
	RunID string `json:"runId"`
	StartedAt time.Time `json:"startedAt"`
	Snapshots map[string]string `json:"snapshots"`
}
