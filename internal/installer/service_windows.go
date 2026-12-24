//go:build windows

package installer

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
)

// WindowsWinSWService registers a native Windows Service via pinned WinSW v2.14.0.
type WindowsWinSWService struct {
	info PlatformInfo
	dl   Downloader
	out  io.Writer
}

func newPlatformServiceManager(info PlatformInfo, dl Downloader, out io.Writer) ServiceManager {
	return &WindowsWinSWService{info: info, dl: dl, out: out}
}

func (s *WindowsWinSWService) winswPath() string    { return filepath.Join(filepath.Dir(s.info.BinPath), "winsw.exe") }
func (s *WindowsWinSWService) winswXMLPath() string { return filepath.Join(filepath.Dir(s.info.BinPath), "winsw.xml") }

func powershellBin() string {
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	return filepath.Join(root, "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
}

func (s *WindowsWinSWService) Stop() error {
	if _, err := os.Stat(s.winswPath()); err == nil {
		_ = exec.Command(s.winswPath(), "stop").Run()
	}
	_ = exec.Command(powershellBin(), "-NoProfile", "-Command",
		fmt.Sprintf("Stop-ScheduledTask -TaskName '%s' -ErrorAction SilentlyContinue", WindowsDisplay)).Run()
	return nil
}

func (s *WindowsWinSWService) StartExisting() (bool, error) {
	if _, err := os.Stat(s.winswPath()); err != nil {
		return false, nil
	}
	if _, err := os.Stat(s.winswXMLPath()); err != nil {
		return false, nil
	}
	cmd := exec.Command(s.winswPath(), "start")
	cmd.Stdout, cmd.Stderr = s.out, s.out
	if err := cmd.Run(); err != nil {
		return true, err
	}
	_, _ = fmt.Fprintf(s.out, "Restarted Windows Service '%s' (%s).\n", WindowsDisplay, ServiceName)
	return true, nil
}

func (s *WindowsWinSWService) Install() error {
	_ = exec.Command(powershellBin(), "-NoProfile", "-Command",
		fmt.Sprintf("Unregister-ScheduledTask -TaskName '%s' -Confirm:$false -ErrorAction SilentlyContinue", WindowsDisplay)).Run()

	if _, err := os.Stat(s.winswPath()); err == nil {
		_, _ = fmt.Fprintln(s.out, "Removing existing Jellyfin-RPC Windows Service (may prompt for administrator)...")
		_ = exec.Command(s.winswPath(), "stop").Run()
		_ = exec.Command(s.winswPath(), "uninstall").Run()
	}

	if err := s.dl.Download(WinSWURL, s.winswPath(), false); err != nil {
		return err
	}

	xmlContent := fmt.Sprintf(`<service>
    <id>%s</id>
    <name>%s</name>
    <description>This service is running Jellyfin-RPC for Discord Rich Presence support</description>
    <executable>%s</executable>
    <arguments>-c "%s" -i "%s"</arguments>
    <onfailure action="restart" delay="10 sec"/>
    <log mode="roll-by-size">
        <sizeThreshold>5120</sizeThreshold>
        <keepFiles>3</keepFiles>
    </log>
</service>
`, ServiceName, WindowsDisplay, s.info.BinPath, s.info.ConfigPath(), s.info.URLsPath())

	if err := os.WriteFile(s.winswXMLPath(), []byte(xmlContent), 0o600); err != nil {
		return err
	}

	_, _ = fmt.Fprintln(s.out, "Installing and starting Windows Service (administrator prompt may appear)...")
	installCmd := exec.Command(s.winswPath(), "install")
	installCmd.Stdout, installCmd.Stderr = s.out, s.out
	if err := installCmd.Run(); err != nil {
		return err
	}
	startCmd := exec.Command(s.winswPath(), "start")
	startCmd.Stdout, startCmd.Stderr = s.out, s.out
	if err := startCmd.Run(); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(s.out, "Windows Service '%s' (%s) installed and started.\n", WindowsDisplay, ServiceName)
	return nil
}

func (s *WindowsWinSWService) Uninstall() error {
	_ = s.Stop()
	if _, err := os.Stat(s.winswPath()); err == nil {
		_ = exec.Command(s.winswPath(), "uninstall").Run()
		_ = os.Remove(s.winswPath())
	}
	_ = os.Remove(s.winswXMLPath())
	_ = exec.Command(powershellBin(), "-NoProfile", "-Command",
		fmt.Sprintf("Unregister-ScheduledTask -TaskName '%s' -Confirm:$false -ErrorAction SilentlyContinue", WindowsDisplay)).Run()
	return nil
}
