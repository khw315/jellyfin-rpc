package installer

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeDownloader struct {
	calls []string
}

func (f *fakeDownloader) Download(url, dest string, _ bool) error {
	f.calls = append(f.calls, url)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	return os.WriteFile(dest, []byte("binary"), 0o644)
}

type fakeService struct {
	events []string
}

func (f *fakeService) Stop() error                  { f.events = append(f.events, "stop"); return nil }
func (f *fakeService) StartExisting() (bool, error) { f.events = append(f.events, "start_existing"); return true, nil }
func (f *fakeService) Install() error               { f.events = append(f.events, "install"); return nil }
func (f *fakeService) Uninstall() error             { f.events = append(f.events, "uninstall"); return nil }

func TestResolveAsset(t *testing.T) {
	cases := map[[2]string]string{
		{"windows", "amd64"}: "jellyfin-rpc.exe",
		{"linux", "amd64"}:   "jellyfin-rpc-x86_64-linux",
		{"linux", "arm64"}:   "jellyfin-rpc-arm64-linux",
		{"linux", "arm"}:     "jellyfin-rpc-arm32-linux",
		{"darwin", "arm64"}:  "jellyfin-rpc-arm64-darwin",
		{"darwin", "amd64"}:  "jellyfin-rpc-x86_64-darwin",
	}
	for k, want := range cases {
		got, err := ResolveAsset(k[0], k[1])
		if err != nil || got != want {
			t.Errorf("ResolveAsset(%s,%s) = (%q, %v), want %q", k[0], k[1], got, err, want)
		}
	}
	if _, err := ResolveAsset("plan9", "386"); err == nil {
		t.Fatal("expected error for unsupported platform")
	}
}

func TestManagerUpdateAndUninstall(t *testing.T) {
	dir := t.TempDir()
	info := PlatformInfo{
		OS:        "linux",
		Arch:      "amd64",
		Asset:     "jellyfin-rpc-x86_64-linux",
		BinPath:   filepath.Join(dir, "bin", "jellyfin-rpc"),
		ConfigDir: filepath.Join(dir, "cfg"),
	}
	dl := &fakeDownloader{}
	svc := &fakeService{}
	var out bytes.Buffer
	mgr := NewManager(info, dl, svc, NewConfigWizard(strings.NewReader(""), &out), &out)

	if err := mgr.Update(UpdateOptions{Version: "v2.3.1"}); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if len(dl.calls) != 1 || !strings.HasSuffix(dl.calls[0], "/v2.3.1/jellyfin-rpc-x86_64-linux") {
		t.Fatalf("unexpected download calls: %+v", dl.calls)
	}
	if strings.Join(svc.events, ",") != "stop,start_existing" {
		t.Fatalf("unexpected service events: %+v", svc.events)
	}
	if _, err := os.Stat(info.BinPath); err != nil {
		t.Fatalf("expected binary to exist: %v", err)
	}

	if err := mgr.Uninstall(false); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	if _, err := os.Stat(info.BinPath); !os.IsNotExist(err) {
		t.Fatal("expected binary to be removed on uninstall")
	}
}

func TestConfigWizardInteractive(t *testing.T) {
	answers := strings.Join([]string{
		"http://localhost:8096", // url
		"api-key-123",           // api key
		"alice, bob",            // usernames
		"",                      // status_display_type (default details)
		"n",                     // music
		"n",                     // movies
		"n",                     // blacklist
		"y",                     // show episode names
		"n",                     // leading 0
		"n",                     // divider
		"",                      // app id
		"y",                     // show paused
		"n",                     // custom buttons
		"y",                     // images
		"n",                     // imgur
		"y",                     // catbox
		"",                      // catbox userhash
	}, "\n") + "\n"

	cfgPath := filepath.Join(t.TempDir(), "main.json")
	var out bytes.Buffer
	wiz := NewConfigWizard(strings.NewReader(answers), &out)
	if err := wiz.Run(cfgPath, false); err != nil {
		t.Fatalf("wizard.Run: %v", err)
	}
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read main.json: %v", err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	jf := parsed["jellyfin"].(map[string]any)
	if jf["url"] != "http://localhost:8096" || jf["api_key"] != "api-key-123" {
		t.Fatalf("unexpected jellyfin block: %+v", jf)
	}
	imgs := parsed["images"].(map[string]any)
	if imgs["catbox_images"] != true {
		t.Fatalf("expected catbox_images=true, got %+v", imgs)
	}
}
