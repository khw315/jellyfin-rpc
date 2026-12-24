//go:build darwin

package installer

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
)

// MacOSLaunchdService manages a macOS LaunchAgent plist.
type MacOSLaunchdService struct {
	info PlatformInfo
	out  io.Writer
}

func newPlatformServiceManager(info PlatformInfo, _ Downloader, out io.Writer) ServiceManager {
	return &MacOSLaunchdService{info: info, out: out}
}

func (s *MacOSLaunchdService) plistPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "LaunchAgents", MacOSLabel+".plist")
}

func (s *MacOSLaunchdService) domain() string {
	return fmt.Sprintf("gui/%d", os.Getuid())
}

const (
	launchctlBin = "/bin/launchctl"
	xattrBin     = "/usr/bin/xattr"
)

func (s *MacOSLaunchdService) Stop() error {
	_ = exec.Command(launchctlBin, "bootout", s.domain(), s.plistPath()).Run()
	return nil
}

func (s *MacOSLaunchdService) StartExisting() (bool, error) {
	_ = exec.Command(xattrBin, "-d", "com.apple.quarantine", s.info.BinPath).Run()
	if _, err := os.Stat(s.plistPath()); err != nil {
		return false, nil
	}
	if err := exec.Command(launchctlBin, "bootstrap", s.domain(), s.plistPath()).Run(); err != nil {
		return true, err
	}
	_, _ = fmt.Fprintf(s.out, "Restarted macOS LaunchAgent '%s'.\n", MacOSLabel)
	return true, nil
}

func (s *MacOSLaunchdService) Install() error {
	_ = exec.Command(xattrBin, "-d", "com.apple.quarantine", s.info.BinPath).Run()
	plist := s.plistPath()
	if err := os.MkdirAll(filepath.Dir(plist), 0o750); err != nil {
		return err
	}
	home, _ := os.UserHomeDir()
	logPath := filepath.Join(home, "Library", "Logs", "jellyfin-rpc.log")
	content := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>%s</string>
  <key>ProgramArguments</key><array><string>%s</string></array>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>StandardOutPath</key><string>%s</string>
  <key>StandardErrorPath</key><string>%s</string>
</dict>
</plist>
`, MacOSLabel, s.info.BinPath, logPath, logPath)
	if err := os.WriteFile(plist, []byte(content), 0o600); err != nil {
		return err
	}
	if err := exec.Command(launchctlBin, "bootstrap", s.domain(), plist).Run(); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(s.out, "Autostart set up via macOS LaunchAgent '%s'.\n", MacOSLabel)
	return nil
}

func (s *MacOSLaunchdService) Uninstall() error {
	_ = s.Stop()
	_ = os.Remove(s.plistPath())
	return nil
}
