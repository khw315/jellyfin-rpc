# AGENTS.md — Jellyfin-RPC (Go 1.27.5)

Project-specific instructions for agents working on `github.com/khw315/jellyfin-rpc`.

## Architecture & Design Invariants
- **Go 1.27.5, pure Go (`CGO_ENABLED=0`)**: Keep external dependencies minimal (currently only `github.com/disintegration/imaging`, `golang.org/x/image`, and `github.com/coder/websocket`). Prefer standard library (`flag`, `log/slog`, `net/http`, `os.OpenFile` for Windows named pipes).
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
- Workflows run on a single `ubuntu-latest` runner with parallel `CGO_ENABLED=0` cross-builds and Node 24 compatible action majors (`actions/checkout@v7`, `actions/setup-go@v7`, `actions/upload-artifact@v7`, `actions/cache@v6`). Pin third-party actions (e.g., `golangci/golangci-lint-action`, `softprops/action-gh-release`, `SonarSource/*`) to full commit SHAs (`githubactions:S7637`) and declare `permissions: contents: write` on release workflows.
- `CI: Go Lint & Test` (`.github/workflows/golangci-lint.yml`) runs `go mod verify`, `go vet`, `go test -v -race`, and `golangci-lint` on every push/PR.
- Compress Linux and Windows release binaries with `upx --lzma`; **never** run UPX on macOS (`darwin`) binaries (`CantPackException` / Gatekeeper issues).
- `pkg/jellyfinrpc.Version` defaults to `"dev"` and is injected automatically via `-ldflags -X` from git tag `vX.Y.Z` (or `runtime/debug.ReadBuildInfo()` on `go install`) — **no manual version edits in `types.go` are needed**.
- Tag-driven releases publish 6 raw binaries (`jellyfin-rpc.exe`, `x86_64-linux`, `arm64-linux`, `arm32-linux`, `x86_64-darwin`, `arm64-darwin`) plus `checksums.txt` and `CHANGELOG.md` notes: push `vX.Y.Z` for Stable (`release.yml`) or `vX.Y.Z-*` for Pre-Release (`prerelease.yml`).
- Always pass `-R khw315/jellyfin-rpc` to `gh` commands so `gh` does not default to the archived upstream repository (`justradical/jellyfin-rpc`).
- Group changes into atomic conventional commits.

## Security & SonarCloud Invariants
- Maintain SonarCloud Quality Gate `OK` (Grade A across Reliability, Security, Maintainability, and Security Hotspots; `0` open issues; `<3%` duplication; `>=80%` overall and New Code coverage).
- **No `PATH`-dependent `exec.Command` (`go:S4036`)**: resolve fixed absolute system binary paths (e.g., `/bin/launchctl`, `/usr/bin/xattr`, `/usr/bin/systemctl`, `%SystemRoot%\System32\WindowsPowerShell\v1.0\powershell.exe`).
- **Restrictive file permissions (`go:S2612`)**: use `0o600` for downloaded/config/temp files, `0o700` for executables, and `0o750` for service directories.
- **TLS enforcement (`shell:S6506`)**: always pass `--proto '=https' --tlsv1.2` to `curl` in shell scripts.
- **SonarCloud Go config (`.github/workflows/sonarqube.yml`)**: always pair `-Dsonar.sources=.` with `-Dsonar.tests=.`, `-Dsonar.exclusions=**/*_test.go`, `-Dsonar.test.inclusions=**/*_test.go`, `-Dsonar.go.coverage.reportPaths=coverage.out`, and non-Linux coverage exclusions (`scripts/**,**/*_windows.go,**/*_darwin.go,**/updates_disabled.go`).

## Verification Commands
```powershell
go vet ./...
go test -v ./...
go test "-coverprofile=coverage.out" ./...; go tool cover "-func=coverage.out" | Select-Object -Last 1
python -m py_compile scripts/installer.py
$env:CGO_ENABLED="0"; go build -trimpath -ldflags="-s -w" -o bin/jellyfin-rpc.exe ./cmd/jellyfin-rpc
```
*(In PowerShell, always quote `"-coverprofile=coverage.out"` and `"-func=coverage.out"` so `.out` is not split as a separate argument.)*
