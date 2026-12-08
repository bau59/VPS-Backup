# Changelog

## Unreleased

- Add native Windows and macOS application icons from a shared source design.
- Add reusable backup profile presets and target selection for applications, databases, users, system configuration, Docker, web servers, Open Go Panel and custom paths.
- Keep profiles independent of server connections and preserve compatibility with existing profile configuration.
- Clarify that profiles store a backup plan until backup and restore execution is implemented.

## 0.1.1

- Package macOS builds as installable `.app` bundles in `.dmg` and `.zip` archives.
- Validate macOS bundle metadata, executable architecture, code signature, and installer contents in CI.
- Document macOS installation and in-place updates without deleting local configuration or Keychain credentials.

## Unreleased

- Initial Wails v3 desktop scaffold.
- SSH password and private-key authentication.
- Operating-system keyring integration.
- SSH host-key fingerprint pinning.
- SFTP directory browser.
- Reusable backup profile configuration.
- Cross-platform CI and release build workflows.
