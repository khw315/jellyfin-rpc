//go:build !windows && !darwin

package installer

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func newPlatformServiceManager(info PlatformInfo, _ Downloader, out io.Writer) ServiceManager {
	if _, err := exec.LookPath("systemctl"); err == nil {
		return &SystemdUserService{info: info, out: out}
	}
	return &CrontabService{info: info, out: out}
}

// SystemdUserService manages a Linux systemd --user service.
type SystemdUserService struct {
	info PlatformInfo
	out  io.Writer
}

func (s *SystemdUserService) unitPath() string {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "systemd", "user", ServiceName+".service")
}

func (s *SystemdUserService) Stop() error {
	_ = exec.Command("systemctl", "--user", "stop", ServiceName+".service").Run()
	return nil
}

func (s *SystemdUserService) StartExisting() (bool, error) {
	if _, err := os.Stat(s.unitPath()); err != nil {
		return false, nil
	}
	if err := exec.Command("systemctl", "--user", "start", ServiceName+".service").Run(); err != nil {
		return true, err
	}
	fmt.Fprintf(s.out, "Restarted systemd user service '%s.service'.\n", ServiceName)
	return true, nil
}

func (s *SystemdUserService) Install() error {
	unit := s.unitPath()
	if err := os.MkdirAll(filepath.Dir(unit), 0o755); err != nil {
		return err
	}
	content := fmt.Sprintf(`[Unit]
Description=Jellyfin-RPC Service
Documentation=https://github.com/%s
After=network-online.target

[Service]
Type=simple
ExecStart=%s
Restart=on-failure
RestartSec=5

[Install]
WantedBy=default.target
`, Repo, s.info.BinPath)
	if err := os.WriteFile(unit, []byte(content), 0o644); err != nil {
		return err
	}
	_ = exec.Command("systemctl", "--user", "daemon-reload").Run()
	if err := exec.Command("systemctl", "--user", "enable", "--now", ServiceName+".service").Run(); err != nil {
		return err
	}
	fmt.Fprintf(s.out, "Autostart set up via systemd user service '%s.service'.\n", ServiceName)
	return nil
}

func (s *SystemdUserService) Uninstall() error {
	_ = exec.Command("systemctl", "--user", "disable", "--now", ServiceName+".service").Run()
	_ = os.Remove(s.unitPath())
	_ = exec.Command("systemctl", "--user", "daemon-reload").Run()
	return nil
}

// CrontabService is a fallback Linux service manager for non-systemd systems.
type CrontabService struct {
	info PlatformInfo
	out  io.Writer
}

func (s *CrontabService) Stop() error {
	_ = exec.Command("pkill", "-f", s.info.BinPath).Run()
	return nil
}

func (s *CrontabService) StartExisting() (bool, error) {
	cur, _ := exec.Command("crontab", "-l").Output()
	if !strings.Contains(string(cur), s.info.BinPath) {
		return false, nil
	}
	cmd := exec.Command(s.info.BinPath)
	if err := cmd.Start(); err != nil {
		return true, err
	}
	fmt.Fprintln(s.out, "Restarted Jellyfin-RPC in background.")
	return true, nil
}

func (s *CrontabService) Install() error {
	entry := fmt.Sprintf("@reboot %s >/tmp/jellyfin-rpc.log 2>&1 &", s.info.BinPath)
	cur, _ := exec.Command("crontab", "-l").Output()
	if !strings.Contains(string(cur), s.info.BinPath) {
		newCron := strings.TrimLeft(strings.TrimRight(string(cur), "\n")+"\n"+entry+"\n", "\n")
		cmd := exec.Command("crontab", "-")
		cmd.Stdin = strings.NewReader(newCron)
		if err := cmd.Run(); err != nil {
			return err
		}
	}
	if err := exec.Command(s.info.BinPath).Start(); err != nil {
		return err
	}
	fmt.Fprintln(s.out, "Registered @reboot crontab entry and started Jellyfin-RPC in background.")
	return nil
}

func (s *CrontabService) Uninstall() error {
	_ = s.Stop()
	cur, _ := exec.Command("crontab", "-l").Output()
	if !strings.Contains(string(cur), s.info.BinPath) {
		return nil
	}
	var kept []string
	for _, line := range strings.Split(string(cur), "\n") {
		if line != "" && !strings.Contains(line, s.info.BinPath) {
			kept = append(kept, line)
		}
	}
	body := ""
	if len(kept) > 0 {
		body = strings.Join(kept, "\n") + "\n"
	}
	cmd := exec.Command("crontab", "-")
	cmd.Stdin = strings.NewReader(body)
	_ = cmd.Run()
	return nil
}
