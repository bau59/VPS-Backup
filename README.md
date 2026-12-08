# VPS Backup

Cross-platform desktop application for backing up Linux VPS hosts over SSH.

## Build targets

- Windows x64
- Linux x64
- Linux ARM64
- macOS Intel (x64)
- macOS Apple Silicon (ARM64)

## Stack

- Go 1.26+
- Wails v3.0.0
- Alpine.js
- Tailwind CSS 4
- Vite
- SSH / SFTP
- Restic is planned as the backup engine

## Current scope

The initial scaffold includes:

- SSH server profiles with password or private-key authentication.
- SSH host-key fingerprint verification (trust on first use; changed keys require explicit confirmation).
- Passwords and key passphrases stored in the operating system keyring.
- Local server and backup-profile configuration.
- SFTP directory browser for selecting remote paths.
- Reusable, server-independent backup profiles with presets for full VPS, Open Go Panel, web projects, databases and custom files.
- A separate local Restic repository directory selected on the user's computer for each profile.
- Typed profile items for remote files/directories, individual databases and server components, each with an explicit restore destination where applicable.
- Presets for full VPS recovery and Open Go Panel migration, including database discovery, Caddy/Nginx, users, system configuration, systemd, cron, Docker, SSH and firewall components.
- Legacy profile paths and target categories are converted to typed items when loaded.
- Exclude patterns for file backup items.
- Native Windows/macOS application icons and a Linux window icon generated from one source artwork.
- GitHub Actions builds for Windows, Linux x64/ARM64, macOS Intel and Apple Silicon.

Profiles currently store a typed backup plan and restore destinations only. Remote discovery, streaming backup into Restic, snapshot history and restore workflows are not implemented yet. The Open Go Panel preset defines the intended recovery components; it does not yet collect or restore them.

## Development prerequisites

- Go 1.26 or newer
- Node.js 22+
- Wails v3 CLI 3.0.0
- Platform dependencies required by Wails

Install Wails:

```sh
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.0.0
wails3 doctor
```

Run the application in development mode:

```sh
wails3 dev
```

Build for the current platform:

```sh
wails3 build
```

The build output is written to `bin/`.

## Linux dependencies

On Ubuntu 24.04:

```sh
sudo apt-get install build-essential pkg-config libgtk-4-dev libwebkitgtk-6.0-dev
```

Wails v3's default Linux backend uses GTK4 and WebKitGTK 6.0.

## Local data and credentials

Application configuration is stored under the operating system's user config directory in `vps-backup/config.json`.

SSH passwords and key passphrases are stored separately through the operating system keyring. They are not written to the JSON configuration.

SSH host keys are pinned by SHA-256 fingerprint. The first connection displays the observed fingerprint and requires explicit user approval. A changed fingerprint blocks the connection until the user verifies and explicitly replaces it.

## Installation

### macOS

Download the DMG that matches the Mac:

- Apple Silicon (M1/M2/M3/M4): `vps-backup-macos-arm64.dmg`
- Intel: `vps-backup-macos-amd64.dmg`

Open the DMG and drag `VPS Backup.app` to `Applications`. To update, quit VPS Backup, open the new DMG and replace the existing app. Do not uninstall the previous version first.

The app keeps its configuration in the macOS user configuration directory (`~/Library/Application Support/vps-backup/config.json`) and credentials in Keychain. Replacing the app does not remove either. The application icon is included in the app bundle.

ZIP files contain the same `.app` bundle for users who prefer an archive.

The macOS builds are ad-hoc signed, not Developer ID signed or notarized. macOS may still show a Gatekeeper warning. For first launch, use Finder's Control-click > Open flow if required. Removing that warning completely requires an Apple Developer ID certificate and notarization.

### Windows and Linux

Download the executable matching the operating system and CPU architecture from the GitHub Release. Linux builds require GTK4 and WebKitGTK 6.0 system libraries.

## Releases

Pushing a tag matching `v*` starts the release workflow. It builds Windows and Linux executables and packages macOS as a native `.app` distributed in both `.dmg` and `.zip` formats. Every release includes SHA256 checksums.
