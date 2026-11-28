# Jellyfin-RPC Installation Guide

Step-by-step guide to automatically download the prebuilt **Jellyfin-RPC** binary from [GitHub Releases](https://github.com/khw315/jellyfin-rpc/releases/latest) and register it as a background service on **Windows**, **Linux**, **macOS**, and other platforms.

---

## Prerequisites

1. **Discord Desktop** installed and running (logged in).
2. A reachable **Jellyfin Server** and an **API Key** (Jellyfin Dashboard → **API Keys** → **+**).

---

## Quick Install (All Platforms — Single Script)

Requires **Python 3.8+** (standard library only, no third-party packages). Automatically detects Windows, Linux (`x86_64`/`arm64`/`arm32`), or macOS (`arm64`/`x86_64`), downloads the latest prebuilt binary from GitHub Releases, creates `main.json` if missing, and registers a background user service.

**Windows (PowerShell):**
```powershell
irm https://raw.githubusercontent.com/khw315/jellyfin-rpc/main/scripts/installer.py -OutFile installer.py
python installer.py
```

**Linux / macOS (interactive):**
```bash
curl -fsSL https://raw.githubusercontent.com/khw315/jellyfin-rpc/main/scripts/installer.py -o installer.py
python3 installer.py
```

**Non-interactive (auto-download + enable background service):**
```bash
curl -fsSL https://raw.githubusercontent.com/khw315/jellyfin-rpc/main/scripts/installer.py | python3 - --yes
```

**Update to the latest release (preserves `main.json` and restarts the existing service):**
```powershell
# Windows (PowerShell)
irm https://raw.githubusercontent.com/khw315/jellyfin-rpc/main/scripts/installer.py -OutFile installer.py
python installer.py --update
```
```bash
# Linux / macOS
curl -fsSL https://raw.githubusercontent.com/khw315/jellyfin-rpc/main/scripts/installer.py | python3 - --update
```

**Uninstall (all platforms):**
```bash
python3 installer.py --uninstall          # keeps main.json
python3 installer.py --uninstall --purge  # also removes config directory
```

---

## Manual Step-by-Step by Platform

---

## 1. Windows (x86_64)

### Install & Register Windows Service (PowerShell — Administrator)

1. Open **PowerShell as Administrator** and run:
   ```powershell
   $InstallDir = "$env:LOCALAPPDATA\jellyfin-rpc"
   $ConfigDir  = "$env:APPDATA\jellyfin-rpc"
   $ExePath    = "$InstallDir\jellyfin-rpc.exe"
   $ConfigPath = "$ConfigDir\main.json"
   $UrlsPath   = "$ConfigDir\urls.json"

   New-Item -ItemType Directory -Force -Path $InstallDir, $ConfigDir | Out-Null

   # Download latest prebuilt binary & WinSW service wrapper
   Invoke-WebRequest -Uri "https://github.com/khw315/jellyfin-rpc/releases/latest/download/jellyfin-rpc.exe" -OutFile $ExePath
   Invoke-WebRequest -Uri "https://github.com/winsw/winsw/releases/download/v2.14.0/WinSW-x64.exe" -OutFile "$InstallDir\winsw.exe"

   # Download example config if main.json does not exist
   if (!(Test-Path $ConfigPath)) {
       Invoke-WebRequest -Uri "https://raw.githubusercontent.com/khw315/jellyfin-rpc/main/example.json" -OutFile $ConfigPath
   }

   # Write WinSW service definition
   @"
   <service>
       <id>jellyfin-rpc</id>
       <name>Jellyfin-RPC</name>
       <description>This service is running Jellyfin-RPC for Discord Rich Presence support</description>
       <executable>$ExePath</executable>
       <arguments>-c "$ConfigPath" -i "$UrlsPath"</arguments>
       <onfailure action="restart" delay="10 sec"/>
   </service>
   "@ | Set-Content -Encoding UTF8 "$InstallDir\winsw.xml"
   ```
2. Edit `%APPDATA%\jellyfin-rpc\main.json` with your Jellyfin `url`, `api_key`, and `username` (remove the `blacklist` block if unused):
   ```powershell
   notepad "$env:APPDATA\jellyfin-rpc\main.json"
   ```
3. Install and start the Windows Service:
   ```powershell
   & "$env:LOCALAPPDATA\jellyfin-rpc\winsw.exe" install
   & "$env:LOCALAPPDATA\jellyfin-rpc\winsw.exe" start
   ```

### Manage / Uninstall (Windows)

```powershell
# Check status
Get-Service -Name "jellyfin-rpc"

# Stop & remove service
& "$env:LOCALAPPDATA\jellyfin-rpc\winsw.exe" stop
& "$env:LOCALAPPDATA\jellyfin-rpc\winsw.exe" uninstall
Remove-Item -Recurse -Force "$env:LOCALAPPDATA\jellyfin-rpc"
```

---

## 2. Linux (x86_64, ARM64, ARM32 / Raspberry Pi)

### Install & Register `systemd` User Service

1. Run the following script to auto-detect your CPU architecture, download the prebuilt binary, and register a `systemd --user` service:
   ```bash
   set -euo pipefail

   case "$(uname -m)" in
     x86_64)        BIN="jellyfin-rpc-x86_64-linux" ;;
     aarch64|arm64) BIN="jellyfin-rpc-arm64-linux" ;;
     armv7l|armv7*) BIN="jellyfin-rpc-arm32-linux" ;;
     *) echo "Unsupported architecture: $(uname -m)" >&2; exit 1 ;;
   esac

   mkdir -p "$HOME/.local/bin" "$HOME/.config/jellyfin-rpc" "$HOME/.config/systemd/user"

   # Download latest prebuilt binary
   curl -fsSL "https://github.com/khw315/jellyfin-rpc/releases/latest/download/${BIN}" -o "$HOME/.local/bin/jellyfin-rpc"
   chmod +x "$HOME/.local/bin/jellyfin-rpc"

   # Download example config if main.json does not exist
   if [ ! -f "$HOME/.config/jellyfin-rpc/main.json" ]; then
     curl -fsSL "https://raw.githubusercontent.com/khw315/jellyfin-rpc/main/example.json" -o "$HOME/.config/jellyfin-rpc/main.json"
   fi

   # Register systemd user service
   cat > "$HOME/.config/systemd/user/jellyfin-rpc.service" <<'EOF'
   [Unit]
   Description=Jellyfin-RPC Service
   After=network-online.target

   [Service]
   Type=simple
   ExecStart=%h/.local/bin/jellyfin-rpc
   Restart=on-failure
   RestartSec=5

   [Install]
   WantedBy=default.target
   EOF

   systemctl --user daemon-reload
   ```
2. Edit `~/.config/jellyfin-rpc/main.json` with your Jellyfin `url`, `api_key`, and `username`:
   ```bash
   nano "$HOME/.config/jellyfin-rpc/main.json"
   ```
3. Enable and start the background service:
   ```bash
   systemctl --user enable --now jellyfin-rpc.service
   ```

> [!NOTE]
> **Discord Flatpak / Snap:** `jellyfin-rpc` automatically probes IPC sockets under `$XDG_RUNTIME_DIR/app/com.discordapp.Discord/`, `$XDG_RUNTIME_DIR/snap.discord/`, and `/tmp/`. No manual symlinks are needed.

### Manage / Uninstall (Linux)

```bash
# Check status & logs
systemctl --user status jellyfin-rpc.service
journalctl --user -u jellyfin-rpc.service -f

# Stop & remove service
systemctl --user disable --now jellyfin-rpc.service
rm -f "$HOME/.config/systemd/user/jellyfin-rpc.service" "$HOME/.local/bin/jellyfin-rpc"
systemctl --user daemon-reload
```

---

## 3. macOS (Apple Silicon & Intel)

### Install & Register `launchd` Background Agent

1. Run the following script in **Terminal** to auto-detect Apple Silicon or Intel, download the prebuilt binary, and register a `launchd` agent:
   ```bash
   set -euo pipefail

   case "$(uname -m)" in
     arm64)  BIN="jellyfin-rpc-arm64-darwin" ;;
     x86_64) BIN="jellyfin-rpc-x86_64-darwin" ;;
     *) echo "Unsupported architecture: $(uname -m)" >&2; exit 1 ;;
   esac

   mkdir -p "$HOME/.local/bin" "$HOME/.config/jellyfin-rpc" "$HOME/Library/LaunchAgents"

   # Download latest prebuilt binary & clear Gatekeeper quarantine
   curl -fsSL "https://github.com/khw315/jellyfin-rpc/releases/latest/download/${BIN}" -o "$HOME/.local/bin/jellyfin-rpc"
   chmod +x "$HOME/.local/bin/jellyfin-rpc"
   xattr -d com.apple.quarantine "$HOME/.local/bin/jellyfin-rpc" 2>/dev/null || true

   # Download example config if main.json does not exist
   if [ ! -f "$HOME/.config/jellyfin-rpc/main.json" ]; then
     curl -fsSL "https://raw.githubusercontent.com/khw315/jellyfin-rpc/main/example.json" -o "$HOME/.config/jellyfin-rpc/main.json"
   fi

   # Register LaunchAgent plist
   cat > "$HOME/Library/LaunchAgents/com.khw315.jellyfin-rpc.plist" <<EOF
   <?xml version="1.0" encoding="UTF-8"?>
   <!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
   <plist version="1.0">
   <dict>
     <key>Label</key>
     <string>com.khw315.jellyfin-rpc</string>
     <key>ProgramArguments</key>
     <array>
       <string>${HOME}/.local/bin/jellyfin-rpc</string>
     </array>
     <key>RunAtLoad</key>
     <true/>
     <key>KeepAlive</key>
     <true/>
     <key>StandardOutPath</key>
     <string>${HOME}/Library/Logs/jellyfin-rpc.log</string>
     <key>StandardErrorPath</key>
     <string>${HOME}/Library/Logs/jellyfin-rpc.log</string>
   </dict>
   </plist>
   EOF
   ```
2. Edit `~/.config/jellyfin-rpc/main.json` with your Jellyfin `url`, `api_key`, and `username`:
   ```bash
   nano "$HOME/.config/jellyfin-rpc/main.json"
   ```
3. Load and start the background service:
   ```bash
   launchctl bootstrap "gui/$(id -u)" "$HOME/Library/LaunchAgents/com.khw315.jellyfin-rpc.plist"
   ```

### Manage / Uninstall (macOS)

```bash
# View logs
tail -f "$HOME/Library/Logs/jellyfin-rpc.log"

# Stop & remove agent
launchctl bootout "gui/$(id -u)" "$HOME/Library/LaunchAgents/com.khw315.jellyfin-rpc.plist" 2>/dev/null || true
rm -f "$HOME/Library/LaunchAgents/com.khw315.jellyfin-rpc.plist" "$HOME/.local/bin/jellyfin-rpc"
```

---

## 4. Other Linux Init Systems (Non-systemd / Alpine / OpenRC)

If your Linux distribution does not use `systemd`, download the prebuilt binary using the same architecture check in Section 2, configure `~/.config/jellyfin-rpc/main.json`, and register it to start at boot via `crontab`:

```bash
(crontab -l 2>/dev/null; echo "@reboot $HOME/.local/bin/jellyfin-rpc >/tmp/jellyfin-rpc.log 2>&1 &") | crontab -
nohup "$HOME/.local/bin/jellyfin-rpc" >/tmp/jellyfin-rpc.log 2>&1 &
```

---

## 5. Updating & Troubleshooting

- **Updating:** Stop the service, re-run the download command for your platform above (your existing `main.json` is preserved), then start the service again.
- **Discord not detected:** Ensure **Discord Desktop** (not the web browser client) is running and *Display current activity as a status message* is enabled under Discord Settings → Activity Privacy.
- **Self-signed HTTPS certificate:** Set `"self_signed_cert": true` under `"jellyfin"` in `main.json`.
- **Debug manually:** Stop the service and run `jellyfin-rpc -v debug` directly in a terminal to inspect detailed logs.
