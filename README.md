# Jellyfin-RPC

[![License](https://img.shields.io/github/license/khw315/jellyfin-rpc?color=purple)](./LICENSE)
[![Go Version](https://img.shields.io/badge/Go-1.27.4-00ADD8?logo=go&logoColor=white)](./go.mod)
[![Latest Release](https://img.shields.io/github/v/release/khw315/jellyfin-rpc)](https://github.com/khw315/jellyfin-rpc/releases/latest)

> [!NOTE]
> This repository is a **Go 1.27.4** rewrite of the archived upstream project [JustRadical/jellyfin-rpc](https://github.com/JustRadical/jellyfin-rpc), preserving 100% feature and configuration compatibility with the original Rust implementation.

Display what you are currently watching or listening to on **Jellyfin** as your **Discord Rich Presence** status. Jellyfin-RPC polls the Jellyfin API directly, so it can run on your desktop alongside Discord with zero Jellyfin server plugins required.

## Features

- **All Jellyfin media types:** Movies, TV Episodes (including multi-episode ranges), Music, Live TV, Books, and Audiobooks.
- **Full Discord Rich Presence:** Watching/Listening activity types, per-media & global `status_display_type` (`name`, `state`, `details`), live progress timestamps, paused indicator with optional `pause_timeout`, and dynamic/custom buttons (up to 2).
- **Flexible display templates:** Supports legacy array/CSV formats and custom `{details_text, state_text, image_text}` templates.
- **Artwork & image hosting:** Direct Jellyfin artwork URLs, Imgur upload, permanent **Catbox.moe** upload, or Litterbox (72h TTL with auto-pruning cache), with built-in square image processing (blurred background or transparent rounded corners).
- **Filtering & Hot-Reload:** Multi-username priority matching, ThemeSong filtering, media type / library / **device** blacklists & whitelists, and automatic `main.json` hot-reload without restarting the service.
- **Real-time WebSocket + HTTP Fallback:** Streams live Jellyfin playback events over `/socket` (`SessionsStart`) for near-instant play/pause/seek/stop updates with smart Discord rate-limit deduplication, and automatically falls back to HTTP polling if WebSocket is unavailable (disable via `"realtime": false`).
- **Diagnostics & Cross-platform:** Built-in `--check` health check (config, HTTP API, WebSocket, Discord IPC) and static pure-Go binaries (`CGO_ENABLED=0`) for Windows, Linux (`x86_64`, `arm64`, `arm32`), and macOS (`arm64`, `x86_64`), including Flatpak/Snap Discord socket detection on Linux.

## Installation

See [INSTALLATIONS.md](./INSTALLATIONS.md) for full step-by-step instructions to automatically download the prebuilt binary from [GitHub Releases](https://github.com/khw315/jellyfin-rpc/releases/latest) and register it as a background service.

Quick install using the multiplatform script (Python 3.8+, stdlib only):

- **Windows (PowerShell):**
  ```powershell
  irm https://raw.githubusercontent.com/khw315/jellyfin-rpc/main/scripts/installer.py -OutFile installer.py
  python installer.py
  ```
- **Linux / macOS:**
  ```bash
  curl -fsSL https://raw.githubusercontent.com/khw315/jellyfin-rpc/main/scripts/installer.py -o installer.py
  python3 installer.py
  ```

## Updating

Jellyfin-RPC checks for new releases at startup and every 24 hours, displaying a subtle notice in the Discord artwork hover tooltip (`Jellyfin-RPC vX.Y.Z — Update vA.B.C available`) when a newer version is released.

To update the binary while preserving `main.json` and restarting your existing background service:

- **Windows (PowerShell):**
  ```powershell
  irm https://raw.githubusercontent.com/khw315/jellyfin-rpc/main/scripts/installer.py -OutFile installer.py
  python installer.py --update
  ```
- **Linux / macOS:**
  ```bash
  curl -fsSL https://raw.githubusercontent.com/khw315/jellyfin-rpc/main/scripts/installer.py | python3 - --update
  ```

## Configuration

Fully compatible with the original `main.json` schema — see [example.json](./example.json) for all available options.

Default config locations:
- **Windows:** `%APPDATA%\jellyfin-rpc\main.json`
- **Linux / macOS:** `~/.config/jellyfin-rpc/main.json` (or `$XDG_CONFIG_HOME/jellyfin-rpc/main.json`)

## CLI Flags

| Flag | Default | Description |
| --- | --- | --- |
| `-c`, `--config` | OS default `main.json` | Path to config file |
| `-i`, `--image-urls-file` | OS default `urls.json` | Path to Imgur/Litterbox URL cache file |
| `-t`, `--wait-time` | `7` | Seconds to wait between polling loops |
| `-v`, `--log-level` | `info` | `trace`, `debug`, `info`, `warn`, `error`, `off` (overridden by `JELLYFIN_RPC_LOG` or `RUST_LOG`) |
| `--check` | `false` | Verify `main.json`, Jellyfin API, and Discord IPC connection, then exit |
| `-V`, `--version` | — | Print version |

## Development

Requires **Go 1.27.4+**:

```bash
go vet ./...
go test -v ./...
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o jellyfin-rpc ./cmd/jellyfin-rpc
```

To disable the GitHub update checker at compile time, pass `-tags noupdates`.

## License

Licensed under [GPL-3.0-or-later](./LICENSE). Originally created by [JustRadical](https://github.com/JustRadical/jellyfin-rpc).
