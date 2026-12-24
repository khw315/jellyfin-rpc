# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [2.4.4] - 2026-12-24

### Changed

- Upgraded Go toolchain to `1.27.5` and updated dependencies (`github.com/coder/websocket` `v1.8.17`, `golang.org/x/image` `v0.49.0`).
- Automated `Version` resolution via build-time `-ldflags` injection and `runtime/debug.ReadBuildInfo()` fallback (`go install ...@vX.Y.Z`), defaulting local source builds to `"dev"`.
- Switched GitHub Release builds to tag-driven Stable (`vX.Y.Z`) and Pre-Release (`vX.Y.Z-*`) workflows with `checksums.txt` and automatic `CHANGELOG.md` release notes extraction, plus `golangci-lint` CI on pushes and pull requests.

### Fixed

- Resolved `errcheck` issues across `cmd/`, `internal/`, and `pkg/` and scoped release workflow `contents: write` permissions to publish jobs only.

## [2.4.3] - 2026-12-24

### Changed

- Deduplicated offline retry logging across Discord IPC reconnects, Jellyfin WebSocket reconnects, and Jellyfin HTTP polling so prolonged outages log a single warning instead of spamming hundreds of kilobytes.
- Configured WinSW Windows service logs with size-based rotation (`5 MB` per file, keeping 3 rotated backups) to prevent unbounded log growth.
- Clarified Windows Discord IPC connection errors to report `discord-ipc-0..9` instead of only the final pipe index.

### Fixed

- Separated Jellyfin HTTP request errors (`ErrJellyfinRequest`) from Discord IPC errors so temporary Jellyfin server or LAN outages no longer tear down and reconnect a healthy Discord Rich Presence connection.

### Security

- Redacted the Jellyfin `api_key` (raw and URL-escaped forms) from WebSocket dial errors and disconnect logs.

## [2.4.2] - 2026-12-05

### Changed

- Cached resolved artwork URLs in memory per media item to eliminate redundant Jellyfin image probes and `urls.json` disk reads on every WebSocket update and HTTP poll.
- Switched `urls.json` cache writes to atomic temporary-file renames to prevent cache corruption if interrupted mid-write.

### Fixed

- Immediately clear Discord Rich Presence when switching playback to a blacklisted library or media type instead of leaving the previous activity stuck on Discord.
- Trimmed whitespace around comma-separated `jellyfin.username` values (for example `"alice, bob"`) so all listed users match Jellyfin sessions reliably.
- Validated 2xx HTTP responses and capped response body reads when probing Jellyfin Primary images and uploading artwork to Imgur, Catbox, and Litterbox.
- Guarded image processing against malformed zero-dimension images before resizing.

### Security

- Added a 1 MiB frame size cap to the Discord IPC reader to prevent out-of-memory crashes from corrupted IPC frames.
- Tightened generated `main.json` (which stores the Jellyfin API key) and `winsw.xml` file permissions to `0o600` (and config directory creation to `0o750`).

## [2.4.1] - 2026-11-29

### Changed

- Consolidated GitHub Actions build and release workflows onto a single `ubuntu-latest` runner with parallel cross-compilation and UPX (`--best --lzma`) binary compression for Linux and Windows release artifacts.
- Deduplicated multipart image upload and cache helpers across `ImgurHost`, `CatboxHost`, and `LitterboxHost` in `pkg/jellyfinrpc/imagehost.go`.
- Configured SonarCloud Go test classification and coverage reporting (`>80%` overall and new code coverage, Grade A across all ratings).

### Security

- Tightened downloaded file permissions in `internal/installer/downloader.go` to `0o600`/`0o700` (`go:S2612`).
- Replaced `PATH`-dependent `exec.Command` invocations with fixed absolute system binary paths in Linux, macOS, and Windows service managers (`go:S4036`).
- Enforced HTTPS/TLS 1.2 (`--proto '=https' --tlsv1.2`) in `scripts/install.sh` (`shell:S6506`).
- Pinned third-party GitHub Actions to full commit SHAs in `.github/workflows/release.yml` and `.github/workflows/sonarqube.yml` (`githubactions:S7637`).

## [2.4.0] - 2026-11-28

### Added

- Zero-dependency built-in Go installer subcommands (`jellyfin-rpc install`, `jellyfin-rpc update`, and `jellyfin-rpc uninstall`) powered by `internal/installer` (OOP/SOLID, pure Go stdlib, Windows `.old` rename-swap for self-update).
- Thin native OS bootstrappers (`scripts/install.ps1` for Windows PowerShell and `scripts/install.sh` for Linux/macOS POSIX `sh`) requiring no Python or Go runtime.

### Changed

- Updated `INSTALLATIONS.md`, `README.md`, and `AGENTS.md` to lead with zero-dependency installation and built-in `jellyfin-rpc update` / `uninstall` commands.
- Refactored `scripts/installer.py` to OOP & SOLID architecture (`PlatformInfo`, `Downloader`, `ServiceManager`, `ConfigWizard`, `Installer`).

## [2.3.1] - 2026-11-28

### Fixed

- Set elapsed `timestamps.start` (from `pausedSince`, without `end`) while media is paused so Discord's elapsed counter ticks live instead of staying frozen at `0:00`.

## [2.3.0] - 2026-11-28

### Added

- Real-time Jellyfin WebSocket (`/socket` + `SessionsStart`) session streaming (`jellyfin.realtime`, enabled by default) with automatic fallback to HTTP polling when WebSocket is unavailable or blocked by a proxy.
- Smart Discord IPC activity deduplication (`Client.SetActivityFromSessions`) that sends updates only on meaningful changes (item/text change, play/pause toggle, seek > 3 seconds, or stop) to prevent rate-limit issues.
- Jellyfin WebSocket `/socket` reachability check in `--check` diagnostics.

## [2.2.0] - 2026-11-28

### Added

- Periodic 24-hour GitHub update checker with SemVer comparison (`isNewerVersion`) alongside startup check.
- Automatic update notice in the Discord artwork hover tooltip (`large_text`) when a newer release is available, preserved across `main.json` hot-reloads.
- Fast-path `--update` (`-u`) flag in `scripts/installer.py` to update the binary and restart the existing background service without modifying `main.json` or reinstalling WinSW.
- Updating guides in `README.md` and `INSTALLATIONS.md`, plus repository `AGENTS.md`.

## [2.1.0] - 2026-11-28

### Added

- Automatic config hot-reload when `main.json` changes, preserving the active Discord IPC connection unless `application_id` changes.
- Permanent Catbox.moe image hosting (`images.catbox_images` and optional `catbox.userhash`) with built-in square image processing.
- Pause timeout (`discord.pause_timeout`, in seconds) to automatically clear Discord Rich Presence when playback remains paused too long.
- Device and client filtering (`jellyfin.whitelist_devices` and `jellyfin.blacklist.devices`, case-insensitive on `DeviceName` and `Client`).
- Diagnostic CLI flag (`--check`) to verify `main.json`, Jellyfin API reachability, and Discord IPC connectivity in one step.
- Global `discord.status_display_type` fallback covering Books, Audiobooks, Live TV, and any media type without an explicit override.
- Catbox.moe and `status_display_type` prompts in `scripts/installer.py`.

### Changed

- `example.json` and `scripts/installer.py` now default `status_display_type` to `"details"` for `music`, `movies`, and `episodes`.
- Litterbox cache (`urls.json`) now automatically prunes all expired entries (>= 72h) on every read.

### Fixed

- Windows installer now registers a proper background Windows Service via WinSW v2.14.0 instead of a Scheduled Task that opened a visible console window.

## [2.0.0] - 2026-11-28

### Added

- Complete Go 1.27.4 rewrite of the archived upstream project [JustRadical/jellyfin-rpc](https://github.com/JustRadical/jellyfin-rpc) with full `main.json` and `urls.json` compatibility.
- Pure-Go Discord IPC client supporting Windows Named Pipes and Unix/Flatpak/Snap sockets, Watching/Listening activity types, `status_display_type`, timestamps, paused state, and dynamic/custom buttons.
- Built-in square artwork processor (blurred background or transparent rounded corners) supporting JPEG, PNG, GIF, and WebP.
- Single multiplatform installer (`scripts/installer.py`) and cross-platform installation guide (`INSTALLATIONS.md`) using prebuilt GitHub Release binaries.
- Graceful shutdown on `SIGINT`/`SIGTERM` that clears Discord Rich Presence before exit.
- Automated `CGO_ENABLED=0` release builds for Windows (`x86_64`), Linux (`x86_64`, `arm64`, `arm32`), and macOS (`arm64`, `x86_64`).

### Removed

- Legacy Rust workspace (`Cargo.toml`, `Cargo.lock`, `jellyfin-rpc/`, `jellyfin-rpc-cli/`).

[unreleased]: https://github.com/khw315/jellyfin-rpc/compare/v2.4.4...HEAD
[2.4.4]: https://github.com/khw315/jellyfin-rpc/compare/v2.4.3...v2.4.4
[2.4.3]: https://github.com/khw315/jellyfin-rpc/compare/v2.4.2...v2.4.3
[2.4.2]: https://github.com/khw315/jellyfin-rpc/compare/v2.4.1...v2.4.2
[2.4.1]: https://github.com/khw315/jellyfin-rpc/compare/v2.4.0...v2.4.1
[2.4.0]: https://github.com/khw315/jellyfin-rpc/compare/v2.3.1...v2.4.0
[2.3.1]: https://github.com/khw315/jellyfin-rpc/compare/v2.3.0...v2.3.1
[2.3.0]: https://github.com/khw315/jellyfin-rpc/compare/v2.2.0...v2.3.0
[2.2.0]: https://github.com/khw315/jellyfin-rpc/compare/v2.1.0...v2.2.0
[2.1.0]: https://github.com/khw315/jellyfin-rpc/compare/v2.0.0...v2.1.0
[2.0.0]: https://github.com/khw315/jellyfin-rpc/compare/1.3.5...v2.0.0
