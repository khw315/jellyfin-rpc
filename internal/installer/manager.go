package installer

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// InstallOptions controls the install subcommand behavior.
type InstallOptions struct {
	Yes               bool
	UseExistingConfig bool
	NoService         bool
	SkipDownload      bool
	Version           string
}

// UpdateOptions controls the update subcommand behavior.
type UpdateOptions struct {
	Version   string
	NoService bool
}

// Manager orchestrates install, update, and uninstall workflows (DIP).
type Manager struct {
	info   PlatformInfo
	dl     Downloader
	svc    ServiceManager
	wizard *ConfigWizard
	out    io.Writer
}

func NewManager(info PlatformInfo, dl Downloader, svc ServiceManager, wizard *ConfigWizard, out io.Writer) *Manager {
	return &Manager{info: info, dl: dl, svc: svc, wizard: wizard, out: out}
}

func (m *Manager) assetURL(version string) string {
	if version == "" || version == "latest" {
		return fmt.Sprintf("https://github.com/%s/releases/latest/download/%s", Repo, m.info.Asset)
	}
	return fmt.Sprintf("https://github.com/%s/releases/download/%s/%s", Repo, version, m.info.Asset)
}

func (m *Manager) Install(opts InstallOptions) error {
	if opts.Yes {
		if _, err := os.Stat(m.info.ConfigPath()); os.IsNotExist(err) {
			url := fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/example.json", Repo, Branch)
			if err := m.dl.Download(url, m.info.ConfigPath(), false); err != nil {
				return err
			}
			_, _ = fmt.Fprintf(m.out, "Created example config at %s\n", m.info.ConfigPath())
		}
	} else {
		if err := m.wizard.Run(m.info.ConfigPath(), opts.UseExistingConfig); err != nil {
			return err
		}
	}

	if !opts.SkipDownload {
		if err := m.ensureBinaryInstalled(opts.Version); err != nil {
			return err
		}
	}

	if !opts.NoService {
		if opts.Yes || m.wizard.Confirm("Do you want to autostart Jellyfin-RPC at login?", true) {
			if err := m.svc.Install(); err != nil {
				return err
			}
		}
	}
	_, _ = fmt.Fprintln(m.out, "Installation complete!")
	return nil
}

// ensureBinaryInstalled copies the running binary into BinPath if invoked from
// another location, or downloads from GitHub Releases if Version is specified.
func (m *Manager) ensureBinaryInstalled(version string) error {
	_ = m.svc.Stop()
	if version != "" && version != "latest" {
		return m.dl.Download(m.assetURL(version), m.info.BinPath, m.info.OS != "windows")
	}
	exe, err := os.Executable()
	if err == nil {
		absExe, _ := filepath.Abs(exe)
		absTarget, _ := filepath.Abs(m.info.BinPath)
		if absExe == absTarget {
			return nil // Already installed at target BinPath (e.g. via bootstrapper)
		}
	}
	return m.dl.Download(m.assetURL("latest"), m.info.BinPath, m.info.OS != "windows")
}

func (m *Manager) Update(opts UpdateOptions) error {
	_, _ = fmt.Fprintln(m.out, "Updating Jellyfin-RPC...")
	_ = m.svc.Stop()
	if err := m.dl.Download(m.assetURL(opts.Version), m.info.BinPath, m.info.OS != "windows"); err != nil {
		return err
	}
	if !opts.NoService {
		restarted, err := m.svc.StartExisting()
		if err != nil {
			return err
		}
		if !restarted {
			_, _ = fmt.Fprintln(m.out, "Binary updated (no registered background service found to restart).")
		}
	}
	_, _ = fmt.Fprintln(m.out, "Update complete!")
	return nil
}

func (m *Manager) Uninstall(purge bool) error {
	if err := m.svc.Uninstall(); err != nil {
		return err
	}
	_ = os.Remove(m.info.BinPath)
	_ = os.Remove(m.info.BinPath + ".old")
	if purge {
		_ = os.RemoveAll(m.info.ConfigDir)
		_, _ = fmt.Fprintln(m.out, "Uninstall complete! Config purged.")
	} else {
		_, _ = fmt.Fprintf(m.out, "Uninstall complete! Config kept at %s\n", m.info.ConfigDir)
	}
	return nil
}
