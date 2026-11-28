#!/usr/bin/env python3
"""Multiplatform OOP/SOLID installer for Jellyfin-RPC (Windows, Linux, macOS).

Downloads prebuilt binaries from khw315/jellyfin-rpc GitHub Releases, preserves
the interactive configuration wizard, and manages native background services
using Python 3 standard library only.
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
from abc import ABC, abstractmethod
from dataclasses import dataclass
from pathlib import Path
from typing import Protocol

REPO = "khw315/jellyfin-rpc"
BRANCH = "main"
SERVICE_NAME = "jellyfin-rpc"
WINDOWS_SERVICE_DISPLAY = "Jellyfin-RPC"
WINSW_RELEASES_API = "https://api.github.com/repos/winsw/winsw/releases?per_page=10"
WINSW_FALLBACK_URL = "https://github.com/winsw/winsw/releases/download/v2.14.0/WinSW-x64.exe"
MACOS_LABEL = "com.khw315.jellyfin-rpc"


def run_cmd(cmd: list[str], check: bool = True) -> subprocess.CompletedProcess[str]:
    return subprocess.run(cmd, check=check, text=True, capture_output=True)


# --- Platform & Paths (SRP) ---

@dataclass(frozen=True)
class PlatformInfo:
    os_kind: str
    asset: str
    bin_path: Path
    config_dir: Path

    @property
    def config_path(self) -> Path:
        return self.config_dir / "main.json"

    @property
    def urls_path(self) -> Path:
        return self.config_dir / "urls.json"

    @classmethod
    def detect(cls) -> PlatformInfo:
        system = platform.system()
        machine = platform.machine().lower()

        os_kind, asset = cls._resolve_asset(system, machine)
        bin_path, config_dir = cls._resolve_paths(os_kind)
        return cls(os_kind=os_kind, asset=asset, bin_path=bin_path, config_dir=config_dir)

    @staticmethod
    def _resolve_asset(system: str, machine: str) -> tuple[str, str]:
        if system == "Windows" and machine in ("amd64", "x86_64"):
            return "windows", "jellyfin-rpc.exe"
        if system == "Darwin":
            if machine in ("arm64", "aarch64"):
                return "darwin", "jellyfin-rpc-arm64-darwin"
            if machine in ("x86_64", "amd64"):
                return "darwin", "jellyfin-rpc-x86_64-darwin"
        if system == "Linux":
            if machine in ("x86_64", "amd64"):
                return "linux", "jellyfin-rpc-x86_64-linux"
            if machine in ("aarch64", "arm64", "armv8l"):
                return "linux", "jellyfin-rpc-arm64-linux"
            if machine.startswith("armv7") or machine.startswith("arm"):
                return "linux", "jellyfin-rpc-arm32-linux"
        sys.exit(f"Unsupported platform: {system} ({machine})")

    @staticmethod
    def _resolve_paths(os_kind: str) -> tuple[Path, Path]:
        if os_kind == "windows":
            install_dir = Path(os.environ["LOCALAPPDATA"]) / "jellyfin-rpc"
            config_dir = Path(os.environ["APPDATA"]) / "jellyfin-rpc"
            return install_dir / "jellyfin-rpc.exe", config_dir

        xdg = os.environ.get("XDG_CONFIG_HOME")
        config_base = Path(xdg) if xdg else Path.home() / ".config"
        return Path.home() / ".local" / "bin" / "jellyfin-rpc", config_base / "jellyfin-rpc"


# --- Downloader Abstraction (ISP / DIP) ---

class Downloader(Protocol):
    def download(self, url: str, dest: Path, executable: bool = False) -> None: ...


class HTTPDownloader:
    """Downloads files atomically via stdlib urllib."""

    def download(self, url: str, dest: Path, executable: bool = False) -> None:
        dest.parent.mkdir(parents=True, exist_ok=True)
        tmp = dest.with_suffix(dest.suffix + ".tmp")
        print(f"Downloading {url} -> {dest}")
        req = urllib.request.Request(url, headers={"User-Agent": "jellyfin-rpc-installer"})
        with urllib.request.urlopen(req, timeout=60) as resp, open(tmp, "wb") as out:
            shutil.copyfileobj(resp, out)
        if executable:
            tmp.chmod(tmp.stat().st_mode | stat.S_IXUSR | stat.S_IXGRP | stat.S_IXOTH)
        os.replace(tmp, dest)


# --- OS Service Managers (OCP / LSP / DIP) ---

class ServiceManager(ABC):
    def __init__(self, info: PlatformInfo, downloader: Downloader) -> None:
        self.info = info
        self.downloader = downloader

    @abstractmethod
    def stop(self) -> None: ...

    @abstractmethod
    def start_existing(self) -> bool: ...

    @abstractmethod
    def install(self) -> None: ...

    @abstractmethod
    def uninstall(self) -> None: ...


class WindowsWinSWService(ServiceManager):
    """Registers a native Windows Service using the latest valid WinSW release."""

    @property
    def _winsw(self) -> Path:
        return self.info.bin_path.parent / "winsw.exe"

    @property
    def _winsw_xml(self) -> Path:
        return self.info.bin_path.parent / "winsw.xml"

    @staticmethod
    def _resolve_winsw_url() -> str:
        try:
            req = urllib.request.Request(
                WINSW_RELEASES_API,
                headers={"User-Agent": "jellyfin-rpc-installer", "Accept": "application/vnd.github+json"},
            )
            with urllib.request.urlopen(req, timeout=15) as resp:
                releases = json.loads(resp.read().decode("utf-8"))
            for rel in releases:
                if rel.get("prerelease") or rel.get("draft"):
                    continue
                for asset in rel.get("assets", []):
                    if asset.get("name") == "WinSW-x64.exe" and asset.get("browser_download_url"):
                        return str(asset["browser_download_url"])
        except Exception:
            pass
        return WINSW_FALLBACK_URL

    def stop(self) -> None:
        if self._winsw.is_file():
            subprocess.run([str(self._winsw), "stop"], check=False)
        run_cmd([
            "powershell", "-NoProfile", "-Command",
            f"Stop-ScheduledTask -TaskName '{WINDOWS_SERVICE_DISPLAY}' -ErrorAction SilentlyContinue",
        ], check=False)

    def start_existing(self) -> bool:
        if self._winsw.is_file() and self._winsw_xml.is_file():
            subprocess.run([str(self._winsw), "start"], check=True)
            print(f"Restarted Windows Service '{WINDOWS_SERVICE_DISPLAY}' ({SERVICE_NAME}).")
            return True
        return False

    def install(self) -> None:
        run_cmd([
            "powershell", "-NoProfile", "-Command",
            f"Unregister-ScheduledTask -TaskName '{WINDOWS_SERVICE_DISPLAY}' -Confirm:$false -ErrorAction SilentlyContinue",
        ], check=False)

        if self._winsw.is_file():
            print("Removing existing Jellyfin-RPC Windows Service (may prompt for administrator)...")
            subprocess.run([str(self._winsw), "stop"], check=False)
            subprocess.run([str(self._winsw), "uninstall"], check=False)

        self.downloader.download(self._resolve_winsw_url(), self._winsw)
        self._winsw_xml.write_text(f"""<service>
    <id>{SERVICE_NAME}</id>
    <name>{WINDOWS_SERVICE_DISPLAY}</name>
    <description>This service is running Jellyfin-RPC for Discord Rich Presence support</description>
    <executable>{self.info.bin_path}</executable>
    <arguments>-c "{self.info.config_path}" -i "{self.info.urls_path}"</arguments>
    <onfailure action="restart" delay="10 sec"/>
</service>
""", encoding="utf-8")

        print("Installing and starting Windows Service (administrator prompt may appear)...")
        subprocess.run([str(self._winsw), "install"], check=True)
        subprocess.run([str(self._winsw), "start"], check=True)
        print(f"Windows Service '{WINDOWS_SERVICE_DISPLAY}' ({SERVICE_NAME}) installed and started.")

    def uninstall(self) -> None:
        self.stop()
        if self._winsw.is_file():
            subprocess.run([str(self._winsw), "uninstall"], check=False)
            self._winsw.unlink(missing_ok=True)
        self._winsw_xml.unlink(missing_ok=True)
        run_cmd([
            "powershell", "-NoProfile", "-Command",
            f"Unregister-ScheduledTask -TaskName '{WINDOWS_SERVICE_DISPLAY}' -Confirm:$false -ErrorAction SilentlyContinue",
        ], check=False)


class MacOSLaunchdService(ServiceManager):
    """Registers a macOS LaunchAgent and clears Gatekeeper quarantine."""

    @property
    def _plist(self) -> Path:
        return Path.home() / "Library" / "LaunchAgents" / f"{MACOS_LABEL}.plist"

    def stop(self) -> None:
        run_cmd(["launchctl", "bootout", f"gui/{os.getuid()}", str(self._plist)], check=False)

    def start_existing(self) -> bool:
        run_cmd(["xattr", "-d", "com.apple.quarantine", str(self.info.bin_path)], check=False)
        if self._plist.is_file():
            run_cmd(["launchctl", "bootstrap", f"gui/{os.getuid()}", str(self._plist)])
            print(f"Restarted macOS LaunchAgent '{MACOS_LABEL}'.")
            return True
        return False

    def install(self) -> None:
        run_cmd(["xattr", "-d", "com.apple.quarantine", str(self.info.bin_path)], check=False)
        self._plist.parent.mkdir(parents=True, exist_ok=True)
        log_path = Path.home() / "Library" / "Logs" / "jellyfin-rpc.log"
        self._plist.write_text(f"""<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>{MACOS_LABEL}</string>
  <key>ProgramArguments</key><array><string>{self.info.bin_path}</string></array>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>StandardOutPath</key><string>{log_path}</string>
  <key>StandardErrorPath</key><string>{log_path}</string>
</dict>
</plist>
""", encoding="utf-8")
        run_cmd(["launchctl", "bootstrap", f"gui/{os.getuid()}", str(self._plist)])
        print(f"Autostart set up via macOS LaunchAgent '{MACOS_LABEL}'.")

    def uninstall(self) -> None:
        self.stop()
        self._plist.unlink(missing_ok=True)


class SystemdUserService(ServiceManager):
    """Registers a Linux systemd --user service."""

    @property
    def _unit(self) -> Path:
        xdg = os.environ.get("XDG_CONFIG_HOME")
        base = Path(xdg) if xdg else Path.home() / ".config"
        return base / "systemd" / "user" / f"{SERVICE_NAME}.service"

    def stop(self) -> None:
        run_cmd(["systemctl", "--user", "stop", f"{SERVICE_NAME}.service"], check=False)

    def start_existing(self) -> bool:
        if self._unit.is_file():
            run_cmd(["systemctl", "--user", "start", f"{SERVICE_NAME}.service"])
            print(f"Restarted systemd user service '{SERVICE_NAME}.service'.")
            return True
        return False

    def install(self) -> None:
        self._unit.parent.mkdir(parents=True, exist_ok=True)
        self._unit.write_text(f"""[Unit]
Description=Jellyfin-RPC Service
Documentation=https://github.com/{REPO}
After=network-online.target

[Service]
Type=simple
ExecStart={self.info.bin_path}
Restart=on-failure
RestartSec=5

[Install]
WantedBy=default.target
""", encoding="utf-8")
        run_cmd(["systemctl", "--user", "daemon-reload"])
        run_cmd(["systemctl", "--user", "enable", "--now", f"{SERVICE_NAME}.service"])
        print(f"Autostart set up via systemd user service '{SERVICE_NAME}.service'.")

    def uninstall(self) -> None:
        run_cmd(["systemctl", "--user", "disable", "--now", f"{SERVICE_NAME}.service"], check=False)
        self._unit.unlink(missing_ok=True)
        run_cmd(["systemctl", "--user", "daemon-reload"], check=False)


class CrontabService(ServiceManager):
    """Fallback Linux service manager using @reboot crontab + background process."""

    def stop(self) -> None:
        run_cmd(["pkill", "-f", str(self.info.bin_path)], check=False)

    def start_existing(self) -> bool:
        cur = run_cmd(["crontab", "-l"], check=False).stdout
        if str(self.info.bin_path) in cur:
            subprocess.Popen(
                [str(self.info.bin_path)],
                stdout=subprocess.DEVNULL,
                stderr=subprocess.DEVNULL,
                start_new_session=True,
            )
            print("Restarted Jellyfin-RPC in background.")
            return True
        return False

    def install(self) -> None:
        entry = f"@reboot {self.info.bin_path} >/tmp/jellyfin-rpc.log 2>&1 &"
        cur = run_cmd(["crontab", "-l"], check=False).stdout
        if str(self.info.bin_path) not in cur:
            new_cron = (cur.rstrip("\n") + "\n" + entry + "\n").lstrip("\n")
            subprocess.run(["crontab", "-"], input=new_cron, text=True, check=True)
        subprocess.Popen(
            [str(self.info.bin_path)],
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
            start_new_session=True,
        )
        print("Registered @reboot crontab entry and started Jellyfin-RPC in background.")

    def uninstall(self) -> None:
        self.stop()
        cur = run_cmd(["crontab", "-l"], check=False).stdout
        if str(self.info.bin_path) in cur:
            filtered = "\n".join(line for line in cur.splitlines() if str(self.info.bin_path) not in line)
            subprocess.run(["crontab", "-"], input=(filtered + "\n" if filtered else ""), text=True, check=False)


def create_service_manager(info: PlatformInfo, downloader: Downloader) -> ServiceManager:
    if info.os_kind == "windows":
        return WindowsWinSWService(info, downloader)
    if info.os_kind == "darwin":
        return MacOSLaunchdService(info, downloader)
    if shutil.which("systemctl"):
        return SystemdUserService(info, downloader)
    return CrontabService(info, downloader)


# --- Interactive Config Wizard (SRP) ---

class ConfigWizard:
    """Handles interactive main.json configuration prompts."""

    @staticmethod
    def confirm(message: str = "Continue", default: bool | None = None, direct: bool | None = None) -> bool | None:
        prompts = {True: "(Y/n)", False: "(y/N)", None: "(y/n)"}
        full_message = f"{message} {prompts[default]}: "
        valid: dict[str, bool] = {"y": True, "yes": True, "n": False, "no": False}
        if default is not None:
            valid[""] = default

        while (response := input(full_message).strip().lower()) not in valid:
            print("Invalid input, please type y or n")

        output = valid[response]
        if direct is not None and not output:
            return None
        return output

    @staticmethod
    def _split_csv(raw: str) -> list[str] | None:
        items = [item.strip() for item in raw.split(",") if item.strip()]
        return items if items else None

    @staticmethod
    def _choose_status_display_type() -> str:
        valid = {"name", "state", "details"}
        while True:
            choice = input("Status display type under profile name (name/state/details) [Default: details]: ").strip().lower()
            if choice == "":
                return "details"
            if choice in valid:
                return choice
            print("Invalid input, please enter name, state, or details")

    def run(self, config_path: Path, use_existing_flag: bool) -> None:
        print(f"\nWelcome to the Jellyfin-RPC installer\n[https://github.com/{REPO}]\n")

        if config_path.is_file():
            print(f"Found existing config: {config_path}")
            if use_existing_flag or self.confirm("Use existing config?", default=False):
                print("Using existing config")
                return

        jellyfin = self._prompt_jellyfin()
        discord = self._prompt_discord()
        imgur, catbox, images = self._prompt_images()

        config = {
            "jellyfin": jellyfin,
            "discord": discord,
            "imgur": imgur,
            "catbox": catbox,
            "images": images,
        }
        config_path.parent.mkdir(parents=True, exist_ok=True)
        config_path.write_text(json.dumps(config, indent=2) + "\n", encoding="utf-8")
        print(f"\nPlaced config at '{config_path}'")

    def _prompt_jellyfin(self) -> dict[str, object]:
        print("----------Jellyfin----------")
        url = input("URL (include http/https): ").strip()
        api_key = input(f"API key [Create one here: {url.rstrip('/')}/web/index.html#/dashboard/keys]: ").strip()
        print("Enter a single username or enter multiple usernames in a comma separated list.")
        username = self._split_csv(input("username[s]: ")) or [""]

        self_signed_cert = None
        if url.startswith("https://"):
            self_signed_cert = self.confirm("Are you using a self signed certificate?", default=False, direct=True)

        print("If you dont want anything else you can just press enter through all of these")
        status_display_type = self._choose_status_display_type()

        music: dict[str, object] = {"status_display_type": status_display_type}
        if self.confirm("Do you want to customize music display?", default=False):
            print("Enter what you would like to be shown in a comma separated list")
            print("Valid options are year, album and/or genres")
            display = self._split_csv(input("[Default: genres]: "))
            separator = input("Separator [Default: -]: ").strip() or None
            music = {"display": display, "separator": separator, "status_display_type": status_display_type}

        movies: dict[str, object] = {"status_display_type": status_display_type}
        if self.confirm("Do you want to customize movie display?", default=False):
            print("Enter what you would like to be shown in a comma separated list")
            print("Valid options are year, critic-score, community-score and/or genres")
            display = self._split_csv(input("[Default: genres]: "))
            separator = input("Separator [Default: -]: ").strip() or None
            movies = {"display": display, "separator": separator, "status_display_type": status_display_type}

        blacklist = None
        if self.confirm("Do you want to blacklist media types or libraries?", default=False):
            print("Media types 1/2")
            media_types = self._split_csv(input("Valid types are music, movie, episode and/or livetv [Default: ]: "))
            print("Libraries 2/2")
            libraries = self._split_csv(input("Enter libraries to blacklist [Default: ]: "))
            blacklist = {"media_types": media_types, "libraries": libraries}

        show_simple = not self.confirm("Do you want to see episode names in the activity?", default=True)
        append_prefix = self.confirm("Do you want to add a leading 0 to season and episode numbers?", default=False, direct=True)
        add_divider = self.confirm("Do you want to add a divider between numbers, ex. S01 - E01?", default=False, direct=True)

        return {
            "url": url,
            "api_key": api_key,
            "username": username,
            "music": music,
            "movies": movies,
            "episodes": {"status_display_type": status_display_type},
            "blacklist": blacklist,
            "self_signed_cert": self_signed_cert,
            "show_simple": show_simple,
            "append_prefix": append_prefix,
            "add_divider": add_divider,
        }

    def _prompt_discord(self) -> dict[str, object]:
        print("----------Discord----------")
        appid = input("Enter your discord application ID [Default: 1053747938519679018]: ").strip() or None
        show_paused = self.confirm("Do you want to show paused videos?", default=True, direct=True)

        print("----------Buttons----------")
        buttons = None
        if self.confirm("Do you want custom buttons?", default=False):
            buttons = []
            print("Enter 'dynamic' for both name and url to keep a button dynamic, or leave blank for no button.")
            for idx in (1, 2):
                print(f"Button {idx}/2")
                name = input("Choose what the button will show [Default: dynamic]: ").strip()
                btn_url = input("Choose where the button will direct to [Default: dynamic]: ").strip()
                if name and btn_url:
                    buttons.append({"name": name, "url": btn_url})

        return {"application_id": appid, "buttons": buttons, "show_paused": show_paused}

    def _prompt_images(self) -> tuple[dict[str, str] | None, dict[str, str] | None, dict[str, bool] | None]:
        print("----------Images----------")
        if not self.confirm("Do you want images?", default=False):
            return None, None, None

        imgur: dict[str, str] | None = None
        catbox: dict[str, str] | None = None
        imgur_images = bool(self.confirm("Do you want to use imgur for images?", default=False, direct=True))
        catbox_images = False
        litterbox_images = False

        if imgur_images:
            imgur = {"client_id": input("Enter your imgur client id: ").strip()}
        elif self.confirm("Do you want to use catbox (permanent) for images?", default=False):
            catbox_images = True
            userhash = input("Enter your catbox userhash (optional, press enter to skip): ").strip() or None
            if userhash:
                catbox = {"userhash": userhash}
        else:
            litterbox_images = bool(self.confirm("Do you want to use litterbox (72h) for images?", default=False, direct=True))

        images = {
            "enable_images": True,
            "imgur_images": imgur_images,
            "catbox_images": catbox_images,
            "litterbox_images": litterbox_images,
        }
        return imgur, catbox, images


# --- Application Orchestrator (DIP) ---

class Installer:
    def __init__(
        self,
        info: PlatformInfo,
        downloader: Downloader,
        service: ServiceManager,
        wizard: ConfigWizard,
    ) -> None:
        self.info = info
        self.downloader = downloader
        self.service = service
        self.wizard = wizard

    def _asset_url(self, version: str) -> str:
        if version == "latest":
            return f"https://github.com/{REPO}/releases/latest/download/{self.info.asset}"
        return f"https://github.com/{REPO}/releases/download/{version}/{self.info.asset}"

    def update(self, version: str, no_service: bool) -> None:
        print("\nUpdating Jellyfin-RPC")
        self.service.stop()
        self.downloader.download(self._asset_url(version), self.info.bin_path, executable=(self.info.os_kind != "windows"))
        if not no_service and not self.service.start_existing():
            print("Binary updated (no registered background service found to restart).")
        print("Update complete!")

    def uninstall(self, purge: bool) -> None:
        self.service.uninstall()
        self.info.bin_path.unlink(missing_ok=True)
        if purge and self.info.config_dir.exists():
            shutil.rmtree(self.info.config_dir)
        print("Uninstall complete!" + (" Config purged." if purge else f" Config kept at {self.info.config_dir}"))

    def install(self, args: argparse.Namespace) -> None:
        if args.yes:
            if not self.info.config_path.exists():
                self.downloader.download(
                    f"https://raw.githubusercontent.com/{REPO}/{BRANCH}/example.json",
                    self.info.config_path,
                )
                print(f"Created example config at {self.info.config_path}")
        else:
            self.wizard.run(self.info.config_path, args.use_existing_config)

        if args.no_install:
            print("Skipping installation")
            return

        if not args.yes and not self.wizard.confirm("Do you want to download Jellyfin-RPC?", default=True):
            print("Exiting...")
            return

        print("\nDownloading Jellyfin-RPC")
        self.service.stop()
        self.downloader.download(self._asset_url(args.version), self.info.bin_path, executable=(self.info.os_kind != "windows"))

        if not args.no_service:
            if args.yes or self.wizard.confirm("Do you want to autostart Jellyfin-RPC at login?", default=True):
                self.service.install()

        print("Installation complete!")


def parse_args() -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Multiplatform Jellyfin-RPC interactive installer & service manager")
    parser.add_argument("--use-existing-config", action="store_true", help="Reuse existing main.json without prompting")
    parser.add_argument("--no-install", action="store_true", help="Only generate config and skip binary download")
    parser.add_argument("--no-service", action="store_true", help="Skip background service registration")
    parser.add_argument("--yes", "-y", action="store_true", help="Non-interactive install (download example config if missing and enable service)")
    parser.add_argument("--update", "-u", action="store_true", help="Update binary to latest (or --version) and restart existing service without modifying config")
    parser.add_argument("--version", default="latest", help="Release tag to download (default: latest)")
    parser.add_argument("--uninstall", action="store_true", help="Stop and remove service & binary")
    parser.add_argument("--purge", action="store_true", help="Also delete config directory when used with --uninstall")
    return parser.parse_args()


def main() -> None:
    args = parse_args()
    info = PlatformInfo.detect()
    downloader = HTTPDownloader()
    service = create_service_manager(info, downloader)
    installer = Installer(info, downloader, service, ConfigWizard())

    if args.uninstall:
        installer.uninstall(args.purge)
    elif args.update:
        installer.update(args.version, args.no_service)
    else:
        installer.install(args)


if __name__ == "__main__":
    main()
