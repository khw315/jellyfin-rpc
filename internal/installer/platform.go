package installer

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

const (
	Repo           = "khw315/jellyfin-rpc"
	Branch         = "main"
	ServiceName    = "jellyfin-rpc"
	WindowsDisplay = "Jellyfin-RPC"
	WinSWURL       = "https://github.com/winsw/winsw/releases/download/v2.14.0/WinSW-x64.exe"
	MacOSLabel     = "com.khw315.jellyfin-rpc"
)

// PlatformInfo holds OS-specific binary asset and filesystem paths.
type PlatformInfo struct {
	OS        string
	Arch      string
	Asset     string
	BinPath   string
	ConfigDir string
}

func (p PlatformInfo) ConfigPath() string { return filepath.Join(p.ConfigDir, "main.json") }
func (p PlatformInfo) URLsPath() string   { return filepath.Join(p.ConfigDir, "urls.json") }

// ResolveAsset maps GOOS/GOARCH to the GitHub Release asset name.
func ResolveAsset(goos, goarch string) (string, error) {
	switch goos {
	case "windows":
		if goarch == "amd64" {
			return "jellyfin-rpc.exe", nil
		}
	case "darwin":
		switch goarch {
		case "arm64":
			return "jellyfin-rpc-arm64-darwin", nil
		case "amd64":
			return "jellyfin-rpc-x86_64-darwin", nil
		}
	case "linux":
		switch goarch {
		case "amd64":
			return "jellyfin-rpc-x86_64-linux", nil
		case "arm64":
			return "jellyfin-rpc-arm64-linux", nil
		case "arm":
			return "jellyfin-rpc-arm32-linux", nil
		}
	}
	return "", fmt.Errorf("unsupported platform: %s/%s", goos, goarch)
}

// Detect resolves PlatformInfo for the current host OS and architecture.
func Detect() (PlatformInfo, error) {
	asset, err := ResolveAsset(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return PlatformInfo{}, err
	}
	binPath, configDir, err := defaultPaths(runtime.GOOS)
	if err != nil {
		return PlatformInfo{}, err
	}
	return PlatformInfo{
		OS:        runtime.GOOS,
		Arch:      runtime.GOARCH,
		Asset:     asset,
		BinPath:   binPath,
		ConfigDir: configDir,
	}, nil
}

func defaultPaths(goos string) (binPath, configDir string, err error) {
	if goos == "windows" {
		localApp := os.Getenv("LOCALAPPDATA")
		appData := os.Getenv("APPDATA")
		if localApp == "" || appData == "" {
			return "", "", errors.New("LOCALAPPDATA or APPDATA environment variable is not set")
		}
		return filepath.Join(localApp, "jellyfin-rpc", "jellyfin-rpc.exe"),
			filepath.Join(appData, "jellyfin-rpc"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", "", err
	}
	configBase := os.Getenv("XDG_CONFIG_HOME")
	if configBase == "" {
		configBase = filepath.Join(home, ".config")
	}
	return filepath.Join(home, ".local", "bin", "jellyfin-rpc"),
		filepath.Join(configBase, "jellyfin-rpc"), nil
}
