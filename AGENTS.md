# AGENTS.md — Jellyfin-RPC (Go 1.27.4)

Project-specific instructions for agents working on `github.com/khw315/jellyfin-rpc`.

## Architecture & Design Invariants
- **Go 1.27.4, pure Go (`CGO_ENABLED=0`)**: Keep external dependencies minimal (currently only `github.com/disintegration/imaging`, `golang.org/x/image`, and `github.com/coder/websocket`). Prefer standard library (`flag`, `log/slog`, `net/http`, `os.OpenFile` for Windows named pipes).
- **OOP & SOLID package layout**:
  - `internal/discordipc`: Binary Discord IPC client (Windows `\\.\pipe\discord-ipc-0..9` and Unix/Flatpak/Snap sockets). Must preserve `type` (`ActivityType`) and `status_display_type` (`Name`/`State`/`Details`) fields on `SET_ACTIVITY`.
  - `internal/imgproc`: Square 1:1 artwork processor (Lanczos3 resize, blurred background or transparent rounded corners, PNG output, JPEG/PNG/GIF/WebP decode).
  - `pkg/jellyfinrpc`: Core library built around small behavioral interfaces (`PresenceSender`, `SessionSource`, `MediaFormatter`, `ImageHost`). Extend media formatting by adding a `MediaFormatter`; extend artwork hosting by adding an `ImageHost`.
  - `internal/installer`: Zero-dependency OOP/SOLID installer (`PlatformInfo`, `Downloader`, `ServiceManager`, `ConfigWizard`, `Manager`) powering `jellyfin-rpc install`, `update`, and `uninstall`.
  - `cmd/jellyfin-rpc`: CLI entry point, `install`/`update`/`uninstall` subcommands, polymorphic `main.json` loader, hot-reload loop, `--check` diagnostics, and fork update checker (`-tags noupdates` to disable).

## Backward Compatibility
- Maintain 100% compatibility with existing `main.json` and `urls.json` files from upstream `JustRadical/jellyfin-rpc`:
  - `jellyfin.username` accepts either a comma-separated string or a string array.
  - `jellyfin.{music,movies,episodes}.display` accepts `[]string`, comma-separated `string`, or `{details_text, state_text, image_text}` object.
  - Image host priority when `images.enable_images` is `true`: `imgur_images` -> `catbox_images` -> `litterbox_images` -> direct Jellyfin URL.
  - Preserve `status_display_type` default `"details"` in `example.json` and `scripts/installer.py`.

## Installer & Documentation Rules
- Write all repository docs (`README.md`, `INSTALLATIONS.md`, `CHANGELOG.md`, PR bodies, release notes) in **English**.
- Keep `CHANGELOG.md` strictly in [Keep a Changelog 1.1.0](https://keepachangelog.com/en/1.1.0/) format with bottom comparison links and no emojis in headings.
- Point all raw GitHub URLs in `INSTALLATIONS.md` and `scripts/installer.py` to branch `main`.
- `scripts/installer.py` must remain Python 3 stdlib-only, preserve all interactive setup wizard prompts, download prebuilt binaries from `khw315/jellyfin-rpc` Releases, and register native background services:
  - **Windows**: Real Windows Service via WinSW pinned to a verified release tag (`v2.14.0`, never unverified `/latest/`).
  - **Linux**: `systemd --user` service (with `@reboot` crontab fallback).
  - **macOS**: `launchd` LaunchAgent (`~/Library/LaunchAgents/com.khw315.jellyfin-rpc.plist`) with Gatekeeper quarantine removal.

## CI/CD & Release Conventions
- Workflows use Node 24 compatible action majors (`actions/checkout@v7`, `actions/setup-go@v7`, `actions/upload-artifact@v7`, `softprops/action-gh-release@v3`) and `permissions: contents: write` on `release.yml`.
- Releases publish 6 static binaries (`jellyfin-rpc.exe`, `x86_64-linux`, `arm64-linux`, `arm32-linux`, `x86_64-darwin`, `arm64-darwin`) triggered by `release: [published]`.
- Group changes into atomic conventional commits.

## Verification Commands
```powershell
go vet ./...
go test -v ./...
python -m py_compile scripts/installer.py
$env:CGO_ENABLED="0"; go build -trimpath -ldflags="-s -w" -o bin/jellyfin-rpc.exe ./cmd/jellyfin-rpc
```
