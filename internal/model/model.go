package model

import "time"

const (
	AuthPassword   = "password"
	AuthPrivateKey = "private_key"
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
	ID              string    `json:"id"`
	Name            string    `json:"name"`
	Description     string    `json:"description,omitempty"`
	IncludePaths    []string  `json:"includePaths"`
	ExcludePatterns []string  `json:"excludePatterns"`
	CreatedAt       time.Time `json:"createdAt"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

type AppInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	OS      string `json:"os"`
	Arch    string `json:"arch"`
}
