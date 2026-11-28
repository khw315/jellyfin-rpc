#!/usr/bin/env python3
"""Multiplatform interactive installer for Jellyfin-RPC (Windows, Linux, macOS).

Preserves the full interactive configuration wizard from main while downloading
prebuilt binaries from khw315/jellyfin-rpc GitHub Releases and registering a
background user service.
"""

from __future__ import annotations

import argparse
import json
import os
import platform
import shutil
import stat
import subprocess
import sys
import urllib.request
from pathlib import Path

REPO = "khw315/jellyfin-rpc"
BRANCH = "main"
SERVICE_NAME = "jellyfin-rpc"
WINDOWS_TASK_NAME = "Jellyfin-RPC"
WINSW_URL = "https://github.com/winsw/winsw/releases/download/v2.14.0/WinSW-x64.exe"
MACOS_LABEL = "com.khw315.jellyfin-rpc"


def confirm(message: str = "Continue", default: bool | None = None, direct: bool | None = None) -> bool | None:
    prompts = {True: "(Y/n)", False: "(y/N)", None: "(y/n)"}
    full_message = f"{message} {prompts[default]}: "

    valid_inputs: dict[str, bool] = {"y": True, "yes": True, "n": False, "no": False}
    if default is not None:
        valid_inputs[""] = default

    while (response := input(full_message).strip().lower()) not in valid_inputs:
        print("Invalid input, please type y or n")

    output = valid_inputs[response]
    if direct is not None and not output:
        return None
    return output


def split_csv(raw: str) -> list[str] | None:
    items = [item.strip() for item in raw.split(",") if item.strip()]
    return items if items else None


def choose_status_display_type() -> str:
    valid = {"name", "state", "details"}
    while True:
        choice = input("Status display type under profile name (name/state/details) [Default: details]: ").strip().lower()
        if choice == "":
            return "details"
        if choice in valid:
            return choice
        print("Invalid input, please enter name, state, or details")


def detect_binary() -> tuple[str, str]:
    system = platform.system()
    machine = platform.machine().lower()

    if system == "Windows":
        if machine in ("amd64", "x86_64"):
            return "windows", "jellyfin-rpc.exe"
    elif system == "Darwin":
        if machine in ("arm64", "aarch64"):
            return "darwin", "jellyfin-rpc-arm64-darwin"
        if machine in ("x86_64", "amd64"):
            return "darwin", "jellyfin-rpc-x86_64-darwin"
    elif system == "Linux":
        if machine in ("x86_64", "amd64"):
            return "linux", "jellyfin-rpc-x86_64-linux"
        if machine in ("aarch64", "arm64", "armv8l"):
            return "linux", "jellyfin-rpc-arm64-linux"
        if machine.startswith("armv7") or machine.startswith("arm"):
            return "linux", "jellyfin-rpc-arm32-linux"

    sys.exit(f"Unsupported platform: {system} ({machine})")


def get_paths(os_kind: str) -> tuple[Path, Path]:
    if os_kind == "windows":
        install_dir = Path(os.environ["LOCALAPPDATA"]) / "jellyfin-rpc"
        config_dir = Path(os.environ["APPDATA"]) / "jellyfin-rpc"
        return install_dir / "jellyfin-rpc.exe", config_dir

    xdg = os.environ.get("XDG_CONFIG_HOME")
    config_base = Path(xdg) if xdg else Path.home() / ".config"
    return Path.home() / ".local" / "bin" / "jellyfin-rpc", config_base / "jellyfin-rpc"


def download_file(url: str, dest: Path, executable: bool = False) -> None:
    dest.parent.mkdir(parents=True, exist_ok=True)
    tmp = dest.with_suffix(dest.suffix + ".tmp")
    print(f"Downloading {url} -> {dest}")
    req = urllib.request.Request(url, headers={"User-Agent": "jellyfin-rpc-installer"})
    with urllib.request.urlopen(req, timeout=60) as resp, open(tmp, "wb") as out:
        shutil.copyfileobj(resp, out)
    if executable:
        tmp.chmod(tmp.stat().st_mode | stat.S_IXUSR | stat.S_IXGRP | stat.S_IXOTH)
    os.replace(tmp, dest)


def run(cmd: list[str], check: bool = True) -> subprocess.CompletedProcess[str]:
    return subprocess.run(cmd, check=check, text=True, capture_output=True)


def interactive_configure(config_path: Path, use_existing_flag: bool) -> None:
    print(f"\nWelcome to the Jellyfin-RPC installer\n[https://github.com/{REPO}]\n")

    if config_path.is_file():
        print(f"Found existing config: {config_path}")
        if use_existing_flag or confirm("Use existing config?", default=False):
            print("Using existing config")
            return

    print("----------Jellyfin----------")
    url = input("URL (include http/https): ").strip()
    api_key = input(f"API key [Create one here: {url.rstrip('/')}/web/index.html#/dashboard/keys]: ").strip()
    print("Enter a single username or enter multiple usernames in a comma separated list.")
    username = split_csv(input("username[s]: ")) or [""]

    self_signed_cert = None
    if url.startswith("https://"):
        self_signed_cert = confirm("Are you using a self signed certificate?", default=False, direct=True)

    print("If you dont want anything else you can just press enter through all of these")

    status_display_type = choose_status_display_type()

    music: dict[str, object] = {"status_display_type": status_display_type}
    if confirm("Do you want to customize music display?", default=False):
        print("Enter what you would like to be shown in a comma separated list")
        print("Remember that it will show in the order you type it in")
        print("Valid options are year, album and/or genres")
        display = split_csv(input("[Default: genres]: "))
        print("Choose the separator between the artist name and the info")
        separator = input("[Default: -]: ").strip() or None
        music = {"display": display, "separator": separator, "status_display_type": status_display_type}

    movies: dict[str, object] = {"status_display_type": status_display_type}
    if confirm("Do you want to customize movie display?", default=False):
        print("Enter what you would like to be shown in a comma separated list")
        print("Remember that it will show in the order you type it in")
        print("Valid options are year, critic-score, community-score and/or genres")
        display = split_csv(input("[Default: genres]: "))
        print("Choose the separator between the info")
        separator = input("[Default: -]: ").strip() or None
        movies = {"display": display, "separator": separator, "status_display_type": status_display_type}

    episodes: dict[str, object] = {"status_display_type": status_display_type}

    blacklist = None
    if confirm("Do you want to blacklist media types or libraries?", default=False):
        print("Media types 1/2")
        media_types = split_csv(input("Valid types are music, movie, episode and/or livetv [Default: ]: "))
        print("Libraries 2/2")
        libraries = split_csv(input("Enter libraries to blacklist [Default: ]: "))
        blacklist = {"media_types": media_types, "libraries": libraries}

    show_simple = not confirm("Do you want to see episode names in the activity?", default=True)
    append_prefix = confirm("Do you want to add a leading 0 to season and episode numbers?", default=False, direct=True)
    add_divider = confirm("Do you want to add a divider between numbers, ex. S01 - E01?", default=False, direct=True)

    jellyfin = {
        "url": url,
        "api_key": api_key,
        "username": username,
        "music": music,
        "movies": movies,
        "episodes": episodes,
        "blacklist": blacklist,
        "self_signed_cert": self_signed_cert,
        "show_simple": show_simple,
        "append_prefix": append_prefix,
        "add_divider": add_divider,
    }

    print("----------Discord----------")
    appid = input("Enter your discord application ID [Default: 1053747938519679018]: ").strip() or None
    show_paused = confirm("Do you want to show paused videos?", default=True, direct=True)

    print("----------Buttons----------")
    buttons = None
    if confirm("Do you want custom buttons?", default=False):
        buttons = []
        print("Enter 'dynamic' for both name and url to keep a button dynamic, or leave blank for no button.")
        for idx in (1, 2):
            print(f"Button {idx}/2")
            name = input("Choose what the button will show [Default: dynamic]: ").strip()
            btn_url = input("Choose where the button will direct to [Default: dynamic]: ").strip()
            if name and btn_url:
                buttons.append({"name": name, "url": btn_url})

    print("----------Images----------")
    imgur = None
    catbox = None
    images = None
    if confirm("Do you want images?", default=False):
        imgur_images = bool(confirm("Do you want to use imgur for images?", default=False, direct=True))
        catbox_images = False
        litterbox_images = False
        if imgur_images:
            client_id = input("Enter your imgur client id: ").strip()
            imgur = {"client_id": client_id}
        elif confirm("Do you want to use catbox (permanent) for images?", default=False):
            catbox_images = True
            userhash = input("Enter your catbox userhash (optional, press enter to skip): ").strip() or None
            if userhash:
                catbox = {"userhash": userhash}
        else:
            litterbox_images = bool(confirm("Do you want to use litterbox (72h) for images?", default=False, direct=True))
        images = {
            "enable_images": True,
            "imgur_images": imgur_images,
            "catbox_images": catbox_images,
            "litterbox_images": litterbox_images,
        }

    config = {
        "jellyfin": jellyfin,
        "discord": {"application_id": appid, "buttons": buttons, "show_paused": show_paused},
        "imgur": imgur,
        "catbox": catbox,
        "images": images,
    }

    config_path.parent.mkdir(parents=True, exist_ok=True)
    config_path.write_text(json.dumps(config, indent=2) + "\n", encoding="utf-8")
    print(f"\nPlaced config at '{config_path}'")


# --- Service management per OS ---

def stop_service(os_kind: str, bin_path: Path | None = None) -> None:
    if os_kind == "windows":
        if bin_path is not None:
            winsw = bin_path.parent / "winsw.exe"
            if winsw.is_file():
                subprocess.run([str(winsw), "stop"], check=False)
        run(["powershell", "-NoProfile", "-Command",
             f"Stop-ScheduledTask -TaskName '{WINDOWS_TASK_NAME}' -ErrorAction SilentlyContinue"], check=False)
    elif os_kind == "darwin":
        plist = Path.home() / "Library" / "LaunchAgents" / f"{MACOS_LABEL}.plist"
        run(["launchctl", "bootout", f"gui/{os.getuid()}", str(plist)], check=False)
    elif shutil.which("systemctl"):
        run(["systemctl", "--user", "stop", f"{SERVICE_NAME}.service"], check=False)


def start_existing_service(os_kind: str, bin_path: Path) -> bool:
    if os_kind == "windows":
        winsw = bin_path.parent / "winsw.exe"
        winsw_xml = bin_path.parent / "winsw.xml"
        if winsw.is_file() and winsw_xml.is_file():
            subprocess.run([str(winsw), "start"], check=True)
            print(f"Restarted Windows Service '{WINDOWS_TASK_NAME}' ({SERVICE_NAME}).")
            return True
        return False
    if os_kind == "darwin":
        run(["xattr", "-d", "com.apple.quarantine", str(bin_path)], check=False)
        plist = Path.home() / "Library" / "LaunchAgents" / f"{MACOS_LABEL}.plist"
        if plist.is_file():
            run(["launchctl", "bootstrap", f"gui/{os.getuid()}", str(plist)])
            print(f"Restarted macOS LaunchAgent '{MACOS_LABEL}'.")
            return True
        return False
    if shutil.which("systemctl"):
        xdg = os.environ.get("XDG_CONFIG_HOME")
        unit = (Path(xdg) if xdg else Path.home() / ".config") / "systemd" / "user" / f"{SERVICE_NAME}.service"
        if unit.is_file():
            run(["systemctl", "--user", "start", f"{SERVICE_NAME}.service"])
            print(f"Restarted systemd user service '{SERVICE_NAME}.service'.")
            return True
    return False


def install_service(os_kind: str, bin_path: Path, config_dir: Path) -> None:
    if os_kind == "windows":
        # Clean up legacy Scheduled Task if present
        run(["powershell", "-NoProfile", "-Command",
             f"Unregister-ScheduledTask -TaskName '{WINDOWS_TASK_NAME}' -Confirm:$false -ErrorAction SilentlyContinue"],
            check=False)

        winsw = bin_path.parent / "winsw.exe"
        winsw_xml = bin_path.parent / "winsw.xml"
        if winsw.is_file():
            print("Removing existing Jellyfin-RPC Windows Service (may prompt for administrator)...")
            subprocess.run([str(winsw), "stop"], check=False)
            subprocess.run([str(winsw), "uninstall"], check=False)

        download_file(WINSW_URL, winsw)
        config_file = config_dir / "main.json"
        urls_file = config_dir / "urls.json"
        winsw_xml.write_text(f"""<service>
    <id>{SERVICE_NAME}</id>
    <name>{WINDOWS_TASK_NAME}</name>
    <description>This service is running Jellyfin-RPC for Discord Rich Presence support</description>
    <executable>{bin_path}</executable>
    <arguments>-c "{config_file}" -i "{urls_file}"</arguments>
    <onfailure action="restart" delay="10 sec"/>
</service>
""", encoding="utf-8")

        print("Installing and starting Windows Service (administrator prompt may appear)...")
        subprocess.run([str(winsw), "install"], check=True)
        subprocess.run([str(winsw), "start"], check=True)
        print(f"Windows Service '{WINDOWS_TASK_NAME}' ({SERVICE_NAME}) installed and started.")
        return

    if os_kind == "darwin":
        run(["xattr", "-d", "com.apple.quarantine", str(bin_path)], check=False)
        plist = Path.home() / "Library" / "LaunchAgents" / f"{MACOS_LABEL}.plist"
        plist.parent.mkdir(parents=True, exist_ok=True)
        log_path = Path.home() / "Library" / "Logs" / "jellyfin-rpc.log"
        plist.write_text(f"""<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>{MACOS_LABEL}</string>
  <key>ProgramArguments</key><array><string>{bin_path}</string></array>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>StandardOutPath</key><string>{log_path}</string>
  <key>StandardErrorPath</key><string>{log_path}</string>
</dict>
</plist>
""", encoding="utf-8")
        run(["launchctl", "bootstrap", f"gui/{os.getuid()}", str(plist)])
        print(f"Autostart set up via macOS LaunchAgent '{MACOS_LABEL}'.")
        return

    if shutil.which("systemctl"):
        xdg = os.environ.get("XDG_CONFIG_HOME")
        unit_dir = (Path(xdg) if xdg else Path.home() / ".config") / "systemd" / "user"
        unit_dir.mkdir(parents=True, exist_ok=True)
        unit = unit_dir / f"{SERVICE_NAME}.service"
        unit.write_text(f"""[Unit]
Description=Jellyfin-RPC Service
Documentation=https://github.com/{REPO}
After=network-online.target

[Service]
Type=simple
ExecStart={bin_path}
Restart=on-failure
RestartSec=5

[Install]
WantedBy=default.target
""", encoding="utf-8")
        run(["systemctl", "--user", "daemon-reload"])
        run(["systemctl", "--user", "enable", "--now", f"{SERVICE_NAME}.service"])
        print(f"Autostart set up via systemd user service '{SERVICE_NAME}.service'.")
    else:
        entry = f"@reboot {bin_path} >/tmp/jellyfin-rpc.log 2>&1 &"
        cur = run(["crontab", "-l"], check=False).stdout
        if str(bin_path) not in cur:
            new_cron = (cur.rstrip("\n") + "\n" + entry + "\n").lstrip("\n")
            subprocess.run(["crontab", "-"], input=new_cron, text=True, check=True)
        subprocess.Popen([str(bin_path)], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, start_new_session=True)
        print("Registered @reboot crontab entry and started Jellyfin-RPC in background.")


def uninstall(os_kind: str, bin_path: Path, config_dir: Path, purge: bool) -> None:
    stop_service(os_kind, bin_path)
    if os_kind == "windows":
        winsw = bin_path.parent / "winsw.exe"
        if winsw.is_file():
            subprocess.run([str(winsw), "uninstall"], check=False)
            winsw.unlink(missing_ok=True)
        (bin_path.parent / "winsw.xml").unlink(missing_ok=True)
        run(["powershell", "-NoProfile", "-Command",
             f"Unregister-ScheduledTask -TaskName '{WINDOWS_TASK_NAME}' -Confirm:$false -ErrorAction SilentlyContinue"],
            check=False)
    elif os_kind == "darwin":
        plist = Path.home() / "Library" / "LaunchAgents" / f"{MACOS_LABEL}.plist"
        plist.unlink(missing_ok=True)
    elif shutil.which("systemctl"):
        run(["systemctl", "--user", "disable", "--now", f"{SERVICE_NAME}.service"], check=False)
        xdg = os.environ.get("XDG_CONFIG_HOME")
        unit = (Path(xdg) if xdg else Path.home() / ".config") / "systemd" / "user" / f"{SERVICE_NAME}.service"
        unit.unlink(missing_ok=True)
        run(["systemctl", "--user", "daemon-reload"], check=False)

    bin_path.unlink(missing_ok=True)
    if purge and config_dir.exists():
        shutil.rmtree(config_dir)
    print("Uninstall complete!" + (" Config purged." if purge else f" Config kept at {config_dir}"))


def main() -> None:
    parser = argparse.ArgumentParser(description="Multiplatform Jellyfin-RPC interactive installer & service manager")
    parser.add_argument("--use-existing-config", action="store_true", help="Reuse existing main.json without prompting")
    parser.add_argument("--no-install", action="store_true", help="Only generate config and skip binary download")
    parser.add_argument("--no-service", action="store_true", help="Skip background service registration")
    parser.add_argument("--yes", "-y", action="store_true", help="Non-interactive install (download example config if missing and enable service)")
    parser.add_argument("--update", "-u", action="store_true", help="Update binary to latest (or --version) and restart existing service without modifying config")
    parser.add_argument("--version", default="latest", help="Release tag to download (default: latest)")
    parser.add_argument("--uninstall", action="store_true", help="Stop and remove service & binary")
    parser.add_argument("--purge", action="store_true", help="Also delete config directory when used with --uninstall")
    args = parser.parse_args()

    os_kind, asset = detect_binary()
    bin_path, config_dir = get_paths(os_kind)
    config_path = config_dir / "main.json"

    if args.uninstall:
        uninstall(os_kind, bin_path, config_dir, args.purge)
        return

    base = (
        f"https://github.com/{REPO}/releases/latest/download"
        if args.version == "latest"
        else f"https://github.com/{REPO}/releases/download/{args.version}"
    )

    if args.update:
        print("\nUpdating Jellyfin-RPC")
        stop_service(os_kind, bin_path)
        download_file(f"{base}/{asset}", bin_path, executable=(os_kind != "windows"))
        if not args.no_service:
            if not start_existing_service(os_kind, bin_path):
                print("Binary updated (no registered background service found to restart).")
        print("Update complete!")
        return

    if args.yes:
        if not config_path.exists():
            download_file(f"https://raw.githubusercontent.com/{REPO}/{BRANCH}/example.json", config_path)
            print(f"Created example config at {config_path}")
    else:
        interactive_configure(config_path, args.use_existing_config)

    if args.no_install:
        print("Skipping installation")
        return

    if not args.yes and not confirm("Do you want to download Jellyfin-RPC?", default=True):
        print("Exiting...")
        return

    print("\nDownloading Jellyfin-RPC")
    stop_service(os_kind, bin_path)
    download_file(f"{base}/{asset}", bin_path, executable=(os_kind != "windows"))

    if not args.no_service:
        if args.yes or confirm("Do you want to autostart Jellyfin-RPC at login?", default=True):
            install_service(os_kind, bin_path, config_dir)

    print("Installation complete!")


if __name__ == "__main__":
    main()
