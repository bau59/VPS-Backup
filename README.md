# VPS Backup

Desktop application for reliable, encrypted backups of Linux VPS servers. Connect over SSH, choose the files and databases to protect, and keep the backup repository on your own computer.

## The everyday workflow

1. **Connect a server** — add a VPS using an SSH password or private key. Host-key verification protects against unexpected server identity changes.
2. **Create a backup plan** — choose the server, discover databases and system components, select application directories, and choose a local repository folder.
3. **Run or schedule backups** — start a backup when needed or install the background runner for automatic execution.
4. **Browse and restore** — open a saved backup, inspect files, export selected content, compare snapshots, or restore selected files and databases to a target VPS.

The main workspace is organized around these tasks. Technical details remain available when needed, without being the first thing the user has to understand.

## What is protected

- Application files and selected server directories.
- MySQL, MariaDB and PostgreSQL databases.
- Selected server configuration components.
- Local backup repositories encrypted and deduplicated by Restic.

Database exports currently use a full SQL stream; file backups use Restic's incremental, deduplicated snapshots. A successful backup run writes a manifest that ties its component snapshots together.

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
- Restic 0.20.0 is bundled for local repository operations and for remote Linux source hosts; all binaries are checksum-verified during CI
- rest-server 0.15.0 is bundled for the local platform and verified against the official release SHA256SUMS

## Current scope

The application includes:

- SSH server profiles with password or private-key authentication.
- SSH host-key fingerprint verification (trust on first use; changed keys require explicit confirmation).
- Passwords and key passphrases stored in the operating system keyring.
- Local server and backup-profile configuration.
- SFTP directory browser for selecting remote paths.
- Reusable backup profiles, each permanently bound to exactly one SSH server; one server can have multiple profiles.
- Live discovery of databases and installed system components from the selected server, plus SFTP browsing for file and directory sources.
- A separate local Restic repository directory selected on the user's computer for each profile.
- Typed profile items for remote files/directories, individual databases and server components, each with an explicit restore destination where applicable.
- Presets for full VPS recovery and Open Go Panel migration, including database discovery, Caddy/Nginx, users, system configuration, systemd, cron, Docker, SSH and firewall components.
- Legacy profile paths and target categories are converted to typed items when loaded.
- Incremental file and system-component backups: the Mac orchestrates a Restic client running on the source VPS, while a loopback-only REST server on the Mac writes directly into the local primary repository through a reverse SSH tunnel. Restic reads only files changed since the selected parent snapshot and stores only new unique data blocks.
- The app offers to install its managed Restic binary into the SSH user's home directory when it is missing. Installation requires an explicit button click and does not replace system packages.
- MySQL/MariaDB/PostgreSQL exports still use the existing SSH-to-Mac stream implementation; database incrementality is a separate next-stage task.
- One Restic snapshot per backup item, grouped by profile/server/run tags, plus a completion manifest snapshot containing original sources, restore destinations and item snapshot IDs.
- Local Restic repository initialization and unlock, with passwords stored in the OS keyring.
- Preflight checks for SSH access, source existence/readability, database dump tools, root privileges, Restic state, estimated source size and free local storage.
- Per-profile Restic retention rules with dry-run preview; old snapshots are forgotten and pruned only after a successful backup manifest. Retention commands wait up to 30 minutes for an existing repository lock and report cleanup warnings separately from backup success.
- Repository statistics and integrity checks, including configurable data subsets and full data reads.
- Selective restore by manifest item, destination path/database-name overrides, cancellation and live transfer progress.
- Per-profile daily, weekly, monthly and custom interval schedules. A separate headless runner is installed as a systemd user service, macOS LaunchAgent or Windows logon task so scheduled backups continue when the GUI is closed.
- A persistent operation journal for backup, restore, preflight, retention, integrity checks and scheduled runs.
- Exclude patterns for streamed file items.
- Native Windows/macOS application icons and a Linux window icon generated from one source artwork.
- GitHub Actions builds for Windows, Linux x64/ARM64, macOS Intel and Apple Silicon.

File and system-component backups run on the source VPS so Restic can compare the current filesystem against its previous snapshot without downloading unchanged files to the Mac. The Mac remains the orchestrator and primary repository owner: it starts a temporary REST server bound only to loopback and exposes it to the VPS through a reverse SSH tunnel. The source Restic client sends encrypted, deduplicated repository data through that tunnel. No full local staging copy is created and no public REST port is opened.

Database exports remain on the existing SSH stream path in this release. They are intentionally not described as incremental; database backup and restore will be redesigned separately. Each backup item gets its own snapshot and each completed run gets a manifest snapshot. A failed or interrupted run is not presented as complete. MySQL/MariaDB exports use single-transaction mode, which provides a consistent point-in-time dump for InnoDB tables; non-transactional tables do not receive that guarantee.

Database discovery and export use the database client access available to the SSH account (for example, MySQL socket authentication or its local client option file; PostgreSQL peer access as the postgres OS account when SSH is root). Separate database credentials are not configured in the app yet.

System-component collectors stream allowlisted server paths for Open Go Panel, applications, Caddy/Nginx, users and groups, OS configuration, systemd, cron, Docker, SSH, firewall and server files. These collectors require a root SSH account. Open Go Panel SQLite state is exported as a logical SQL stream under a read transaction; the dump deliberately omits the `mcp_connections` rows so restoring a server does not resurrect revoked ChatGPT authorization. Docker configuration, container metadata and volume contents are included, but live volume files are not guaranteed to be application-consistent; use database items for MySQL/MariaDB/PostgreSQL.

Restore is available from a completed manifest and can apply only selected items to an explicitly selected root SSH server. File destinations and database names can be overridden before execution. Existing target data may be replaced; file and directory targets receive a timestamped pre-restore copy, while Open Go Panel SQLite restore also keeps the previous database and WAL/SHM files and rolls back if the service fails to start. Docker is stopped during volume extraction and started afterwards; systemd units are reloaded. SSH, firewall, Caddy and Nginx are not restarted automatically. System filesystem archives do not have a full target-side rollback, so back up the target before restoring.

MySQL system schemas are excluded from automatic discovery because restoring them across server versions is unsafe. Non-system MySQL/MariaDB accounts and grants are captured separately, while root and OS-managed accounts are left intact. PostgreSQL global roles are captured and restored.

Retention is profile-specific. Restic's `forget --dry-run --json` is used for preview; the actual forget and prune run only after explicit manual confirmation or after a successful backup when automatic retention is enabled. Integrity checks support structural-only, percentage-subset and full data verification. Full checks can take substantial time and read the complete repository.

The background scheduler is a separate process started at user login. The GUI must install the platform runner once; profile schedules are stored in the local configuration and reloaded by the runner. On Linux this uses a systemd user service, on macOS a LaunchAgent, and on Windows a Task Scheduler logon task. The operation journal is stored locally with a bounded history.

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
