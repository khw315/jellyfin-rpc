# Jellyfin-RPC (Go Rewrite)

Discord Rich Presence client for Jellyfin, rewritten in **Go 1.27.4** with 100% feature parity to the original Rust implementation.

For step-by-step setup on Windows, Linux, macOS, and other platforms, see [INSTALLATIONS.md](./INSTALLATIONS.md).

## Build & Run

```bash
go build -trimpath -ldflags="-s -w" -o jellyfin-rpc ./cmd/jellyfin-rpc
./jellyfin-rpc --help
```

To disable the GitHub update checker at build time:

```bash
go build -tags noupdates -trimpath -ldflags="-s -w" -o jellyfin-rpc ./cmd/jellyfin-rpc
```

## CLI Flags

| Flag | Default | Description |
| --- | --- | --- |
| `-c`, `--config` | OS default (`%APPDATA%\jellyfin-rpc\main.json` / `~/.config/jellyfin-rpc/main.json`) | Path to config file |
| `-i`, `--image-urls-file` | OS default (`urls.json`) | Path to Imgur/Litterbox URL cache file |
| `-t`, `--wait-time` | `7` | Seconds to wait between polling loops |
| `-v`, `--log-level` | `info` | `trace`, `debug`, `info`, `warn`, `error`, `off` (overridden by `JELLYFIN_RPC_LOG` or `RUST_LOG`) |
| `-V`, `--version` | — | Print version |

## Configuration

Fully compatible with [example.json](./example.json) from the original Rust version.

## Test

```bash
go vet ./...
go test -v -race ./...
```
