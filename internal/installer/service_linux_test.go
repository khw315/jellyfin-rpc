//go:build !windows && !darwin

package installer

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLinuxServiceManagers(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmp)

	// Fake executable helper script that records invocations or echoes crontab state.
	fakeBin := filepath.Join(tmp, "fake-bin.sh")
	cronFile := filepath.Join(tmp, "cron.txt")
	script := "#!/bin/sh\n" +
		"if [ \"$1\" = \"-l\" ]; then cat \"" + cronFile + "\" 2>/dev/null || true; exit 0; fi\n" +
		"if [ \"$1\" = \"-\" ]; then cat > \"" + cronFile + "\"; exit 0; fi\n" +
		"exit 0\n"
	if err := os.WriteFile(fakeBin, []byte(script), 0o700); err != nil {
		t.Fatalf("write fake script: %v", err)
	}

	info := PlatformInfo{
		OS:        "linux",
		Arch:      "amd64",
		Asset:     "jellyfin-rpc-x86_64-linux",
		BinPath:   fakeBin,
		ConfigDir: filepath.Join(tmp, "cfg"),
	}

	// Test resolveSystemBin + NewServiceManager constructor
	if got := resolveSystemBin("sh"); !strings.HasSuffix(got, "/sh") {
		t.Fatalf("resolveSystemBin(sh) = %q", got)
	}
	if got := resolveSystemBin("definitely-nonexistent-bin-xyz"); got != "/usr/bin/definitely-nonexistent-bin-xyz" {
		t.Fatalf("resolveSystemBin fallback = %q", got)
	}
	var out bytes.Buffer
	if mgr := NewServiceManager(info, &fakeDownloader{}, &out); mgr == nil {
		t.Fatal("NewServiceManager returned nil")
	}

	// SystemdUserService
	sd := &SystemdUserService{info: info, out: &out, systemctlBin: fakeBin}
	if started, err := sd.StartExisting(); err != nil || started {
		t.Fatalf("StartExisting(missing) = %v, %v", started, err)
	}
	if err := sd.Install(); err != nil {
		t.Fatalf("Systemd Install: %v", err)
	}
	if _, err := os.Stat(sd.unitPath()); err != nil {
		t.Fatalf("expected systemd unit file: %v", err)
	}
	if started, err := sd.StartExisting(); err != nil || !started {
		t.Fatalf("StartExisting(present) = %v, %v", started, err)
	}
	if err := sd.Stop(); err != nil {
		t.Fatalf("Systemd Stop: %v", err)
	}
	if err := sd.Uninstall(); err != nil {
		t.Fatalf("Systemd Uninstall: %v", err)
	}
	if _, err := os.Stat(sd.unitPath()); !os.IsNotExist(err) {
		t.Fatal("expected systemd unit to be removed")
	}

	// CrontabService
	ct := &CrontabService{info: info, out: &out, crontabBin: fakeBin, pkillBin: fakeBin}
	if started, err := ct.StartExisting(); err != nil || started {
		t.Fatalf("Crontab StartExisting(empty) = %v, %v", started, err)
	}
	if err := ct.Install(); err != nil {
		t.Fatalf("Crontab Install: %v", err)
	}
	if started, err := ct.StartExisting(); err != nil || !started {
		t.Fatalf("Crontab StartExisting(present) = %v, %v", started, err)
	}
	if err := ct.Stop(); err != nil {
		t.Fatalf("Crontab Stop: %v", err)
	}
	if err := ct.Uninstall(); err != nil {
		t.Fatalf("Crontab Uninstall: %v", err)
	}

	// Error branches + default XDG_CONFIG_HOME fallback
	t.Setenv("XDG_CONFIG_HOME", "")
	failBin := filepath.Join(tmp, "fail-bin.sh")
	_ = os.WriteFile(failBin, []byte("#!/bin/sh\nexit 1\n"), 0o700)
	sdFail := &SystemdUserService{info: info, out: &out, systemctlBin: failBin}
	if !strings.Contains(sdFail.unitPath(), ".config") {
		t.Fatalf("expected default .config unitPath, got %q", sdFail.unitPath())
	}
	if err := sdFail.Install(); err == nil {
		t.Fatal("expected Systemd Install error on failing systemctl")
	}
	if started, err := sdFail.StartExisting(); !started || err == nil {
		t.Fatalf("expected StartExisting error, got started=%v err=%v", started, err)
	}
	_ = os.Remove(sdFail.unitPath())

	ctFail := &CrontabService{info: info, out: &out, crontabBin: failBin, pkillBin: failBin}
	if err := ctFail.Install(); err == nil {
		t.Fatal("expected Crontab Install error on failing crontab")
	}
}
