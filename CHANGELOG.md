# Changelog

## 0.6.4

- Add confirmed Restic stale-lock cleanup to repository maintenance, using standard unlock without --remove-all.
- Serialize unlock with backup, restore and maintenance operations; record the result in operation history.
- Test that unlock preserves existing snapshots.

## 0.6.3

- Keep local backups by default when deleting a profile; offer explicit irreversible deletion of an exclusively owned Restic repository.
- Validate storage paths, repository layout, snapshot ownership and Restic locks before removing backup data; preserve the selected directory.
- Serialize profile changes and repository initialization with backup, restore and maintenance operations.
- Remove only the deleted profile’s VPS Restic cache and report cleanup or keyring errors.
- Warn users to retain the repository password when keeping backups.

## 0.6.2

- Fix collapsed discovery lists in the backup plan editor; keep refresh controls above the scrollable choices.
- Standardize input, select and action button heights and align search, path and file-picker toolbars.
- Use labeled SVG icon actions, compact plan rows and source-type icons in the backup browser.
- Keep full database dumps, file incrementality and all existing backup/restore behavior unchanged.

## 0.6.1

- Fix light-theme hover, focus, read-only and disabled controls, checkbox and switch contrast, and the plan editor footer.
- Compact the desktop workspace, server and plan lists, source editor and operation history; remove the promotional overview banner.
- Preserve backup, restore, SSH, scheduling and repository behavior.

## 0.6.0

- Reworked the main workspace around a clear overview and primary backup workflow.
- Reorganized navigation and simplified server and backup-plan cards.
- Improved readability, spacing, contrast, controls, dialogs and responsive layouts.
- Kept the existing SSH, Restic, scheduling, backup and restore engines unchanged.

## 0.5.3

- Dedicated local backup section, paged text preview and expanded viewer.
- Per-task backup and restore metrics and persistent operation reports.
- Clear component names and fixed search pagination.


## 0.5.1

- Unify checkbox, radio and contextual help styling.
- Add local encrypted snapshot browsing, path search, bounded text preview and safe file or TAR export.
- Compare matching component snapshots between backup runs and inspect text versions.


## 0.5.0

- Run incremental file and system-component backups on the source VPS with the bundled Restic client, so Restic can compare against the previous snapshot before reading file contents.
- Keep the primary Restic repository on the Mac. A loopback-only REST server receives encrypted Restic data through a reverse SSH tunnel; no local staging copy and no public storage port are used.
- Install a version-pinned, app-managed Restic binary into the SSH user's home directory only after explicit user approval. Existing system Restic packages are not replaced.
- Require the managed Restic installation before a backup profile can be created or saved.
- Back up selected Open Go Panel and system configuration paths as native Restic filesystem snapshots, including additions, modifications and deletions.
- Restore native filesystem snapshots through streamed Restic TAR output, while database streams remain on the existing implementation for the next iteration.
- Report source bytes scanned separately from unique data added to the repository.
- Bundle and checksum-verify rest-server for the local platform and Linux Restic binaries for VPS architectures.

## 0.4.7

- Open a fresh SSH connection for every backup stream instead of reusing a potentially stale session throughout the run.
- Retry one interrupted SSH transfer once from the beginning of the current task while preserving completed snapshots and checkpoint state.
- Stop the remaining tasks when SSH cannot be re-established, preventing cascaded errors from a dead connection.
- Retry only SSH transport failures; report authentication, host-key and remote command failures without automatic retries.

## 0.4.5

- Use build/config.yml as the application version source for desktop builds and Windows metadata.
- Expose the compiled version through --version and validate it before publishing release artifacts.

## 0.4.4

- Retry Restic repository locks for up to 30 minutes during automatic snapshot retention (forget and prune).
- Show separate progress stages while waiting for the repository lock and pruning unused data.
- Keep a completed backup successful when retention cleanup cannot acquire the repository lock; report the cleanup warning separately from backup success.

## 0.4.3

- Add an Open Go Panel migration flow to restore a backup onto a different target VPS.
- Restore selected file and database streams independently, with per-file destination paths and per-database target names.
- Restore Open Go Panel configuration data selectively with rollback copies; do not overwrite OS, SSH, firewall, users, PHP, systemd, Docker, Caddy or Nginx configuration.
- Require Open Go Panel and the selected database engines to be installed and available on the target VPS before restore.
- Exclude unrelated system archives from the Open Go Panel migration flow.
- Keep database dumps independently selectable even when they belong to the same backup profile item.

## 0.4.2

- Fix MySQL/MariaDB account export by reading complete SQL-quoted account names in raw client mode; validate account export before database streams.
- Preserve successful task snapshots across interrupted runs; validate saved snapshots and the task plan before reuse. Explicit restart creates a new run.
- Continue independent tasks after a stream failure and do not write a completion manifest or apply automatic retention for partial runs.
- Add simple retention presets and custom settings, weekday schedules, compact task progress, and collapsible technical explanations.

## 0.4.1

- Fix MySQL/MariaDB account and grants export shell quoting.
- Report backup progress as completed backup items, current item, transferred bytes and live transfer speed; do not count the manifest as a data item.
- Fix checkbox sizing, form controls and responsive profile modal layout.
- Prevent accidental profile-form dismissal and confirm discarding unsaved changes.
- Keep profile form state intact while browsing remote files and handling discovery.

## 0.4.0

- Bind every backup profile to exactly one SSH server while allowing multiple profiles per server.
- Discover actual databases and installed system components from the selected server; choose file and directory sources through the SFTP browser.
- Add profile preflight checks for SSH, source access, dump utilities, root permissions, Restic state, estimated source size and local free space.
- Add profile-specific Restic retention policies with dry-run preview and automatic forget/prune after a successful backup manifest.
- Add repository statistics and structural, subset and full-data integrity checks.
- Add selective restore, destination overrides, cancellation and live transfer progress.
- Add daily, weekly, monthly and custom interval schedules with native background runners for systemd user services, macOS LaunchAgents and Windows Task Scheduler.
- Add persistent operation history for backup, restore, preflight, retention, integrity checks and scheduled runs.
- Serialize local configuration updates across the GUI and background scheduler processes.

## 0.3.0

- Add typed backup items and manifest-based full VPS backup and restore.
- Stream files and database exports directly into Restic without staging SQL dumps on the source VPS.
- Add system-component collectors for Open Go Panel, Caddy/Nginx, users, systemd, cron, Docker, SSH and firewall.
- Add Restic repository initialization, history, cancellation and restore confirmation.

## 0.1.1

- Package macOS builds as installable .app bundles in .dmg and .zip archives.
- Validate macOS bundle metadata, executable architecture, code signature, and installer contents in CI.
- Document macOS installation and in-place updates without deleting local configuration or Keychain credentials.

## 0.1.0

- Initial Wails v3 desktop scaffold.
- SSH password and private-key authentication.
- Operating-system keyring integration.
- SSH host-key fingerprint pinning.
- SFTP directory browser.
- Reusable backup profile configuration.
- Cross-platform CI and release build workflows.
