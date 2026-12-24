package installer

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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

func TestHTTPDownloader(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ok" {
			_, _ = w.Write([]byte("payload-v1"))
			return
		}
		if r.URL.Path == "/v2" {
			_, _ = w.Write([]byte("payload-v2"))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	var out bytes.Buffer
	dl := &HTTPDownloader{Client: srv.Client(), Out: &out}
	dest := filepath.Join(t.TempDir(), "bin", "jellyfin-rpc")

	if err := dl.Download(srv.URL+"/ok", dest, true); err != nil {
		t.Fatalf("Download v1: %v", err)
	}
	got, _ := os.ReadFile(dest)
	if string(got) != "payload-v1" {
		t.Fatalf("got %q", got)
	}

	// Overwrite existing file (exercises Windows .old rename-swap too)
	if err := dl.Download(srv.URL+"/v2", dest, false); err != nil {
		t.Fatalf("Download v2: %v", err)
	}
	got2, _ := os.ReadFile(dest)
	if string(got2) != "payload-v2" {
		t.Fatalf("got %q", got2)
	}

	if err := dl.Download(srv.URL+"/missing", dest, false); err == nil {
		t.Fatal("expected HTTP 404 error")
	}
	if err := dl.Download("://bad", dest, false); err == nil {
		t.Fatal("expected invalid url error")
	}
}

func TestPlatformDetectAndPaths(t *testing.T) {
	info, err := Detect()
	if err != nil {
		t.Fatalf("Detect: %v", err)
	}
	if !strings.HasSuffix(info.ConfigPath(), "main.json") || !strings.HasSuffix(info.URLsPath(), "urls.json") {
		t.Fatalf("unexpected paths: %s, %s", info.ConfigPath(), info.URLsPath())
	}

	t.Setenv("XDG_CONFIG_HOME", "/tmp/xdg")
	binL, cfgL, err := defaultPaths("linux")
	if err != nil || !strings.Contains(binL, "jellyfin-rpc") || !strings.Contains(cfgL, "jellyfin-rpc") {
		t.Fatalf("defaultPaths(linux) = %q, %q, %v", binL, cfgL, err)
	}

	t.Setenv("XDG_CONFIG_HOME", "")
	if binL2, cfgL2, err := defaultPaths("linux"); err != nil || !strings.Contains(binL2, "jellyfin-rpc") || !strings.Contains(cfgL2, ".config") {
		t.Fatalf("defaultPaths(linux default) = %q, %q, %v", binL2, cfgL2, err)
	}

	t.Setenv("LOCALAPPDATA", `C:\Local`)
	t.Setenv("APPDATA", `C:\Roaming`)
	binW, cfgW, err := defaultPaths("windows")
	if err != nil || !strings.Contains(binW, "jellyfin-rpc.exe") || !strings.Contains(cfgW, "jellyfin-rpc") {
		t.Fatalf("defaultPaths(windows) = %q, %q, %v", binW, cfgW, err)
	}
	t.Setenv("LOCALAPPDATA", "")
	if _, _, err := defaultPaths("windows"); err == nil {
		t.Fatal("expected error when LOCALAPPDATA is unset")
	}
}

func TestManagerInstallAndPurge(t *testing.T) {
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

	// Non-interactive --yes install
	if err := mgr.Install(InstallOptions{Yes: true}); err != nil {
		t.Fatalf("Install(--yes): %v", err)
	}
	if len(dl.calls) != 2 {
		t.Fatalf("expected 2 downloads (config + binary), got %+v", dl.calls)
	}

	// Interactive install reusing existing config + pinned version + no service
	if err := mgr.Install(InstallOptions{UseExistingConfig: true, Version: "v2.4.0", NoService: true}); err != nil {
		t.Fatalf("Install(existing): %v", err)
	}

	// Uninstall with purge
	if err := mgr.Uninstall(true); err != nil {
		t.Fatalf("Uninstall(purge): %v", err)
	}
	if _, err := os.Stat(info.ConfigDir); !os.IsNotExist(err) {
		t.Fatal("expected config dir to be purged")
	}
}

func TestConfigWizardAllBranches(t *testing.T) {
	answers := strings.Join([]string{
		"https://jf.example.com", // url (https triggers self-signed prompt)
		"secret-key",             // api key
		"",                       // empty username fallback
		"y",                      // self-signed cert
		"state",                  // status_display_type = state
		"y",                      // customize music
		"year, album",            // music display
		"|",                      // music separator
		"y",                      // customize movies
		"year, genres",           // movies display
		"/",                      // movies separator
		"y",                      // blacklist
		"music",                  // blacklisted media types
		"Private",                // blacklisted libraries
		"n",                      // hide episode names (show_simple=true)
		"y",                      // leading 0
		"y",                      // divider
		"999999",                 // custom discord app id
		"n",                      // hide paused
		"y",                      // custom buttons
		"Site",                   // btn 1 name
		"https://example.com",    // btn 1 url
		"",                       // btn 2 skip name
		"",                       // btn 2 skip url
		"y",                      // images
		"y",                      // imgur
		"imgur-cid",              // imgur client id
	}, "\n") + "\n"

	cfgPath := filepath.Join(t.TempDir(), "main.json")
	var out bytes.Buffer
	wiz := NewConfigWizard(strings.NewReader(answers), &out)
	if err := wiz.Run(cfgPath, false); err != nil {
		t.Fatalf("wizard.Run: %v", err)
	}
	// Run again with useExisting=true
	if err := wiz.Run(cfgPath, true); err != nil {
		t.Fatalf("wizard.Run(existing): %v", err)
	}
	// Also test litterbox + no-images + status_display_type=3
	wiz2 := NewConfigWizard(strings.NewReader("invalid\nname\n"), &out)
	if got := wiz2.chooseStatusDisplayType(); got != "name" {
		t.Fatalf("chooseStatusDisplayType = %q", got)
	}
	wizConfirm := NewConfigWizard(strings.NewReader("maybe\ny\n"), &out)
	if !wizConfirm.Confirm("Proceed?", false) {
		t.Fatal("expected Confirm to retry on invalid input and return true")
	}
	wiz3 := NewConfigWizard(strings.NewReader("n\n"), &out)
	if imgur, catbox, images := wiz3.promptImages(); imgur != nil || catbox != nil || images != nil {
		t.Fatalf("expected all nil when images disabled")
	}
	wiz4 := NewConfigWizard(strings.NewReader("y\nn\nn\ny\n"), &out)
	if _, _, images := wiz4.promptImages(); images == nil {
		t.Fatal("expected litterbox images map")
	}
}

type errDownloader struct{}

func (errDownloader) Download(_, _ string, _ bool) error { return os.ErrPermission }

type errService struct{ startFound bool; startErr, installErr, uninstallErr error }

func (e errService) Stop() error                  { return nil }
func (e errService) StartExisting() (bool, error) { return e.startFound, e.startErr }
func (e errService) Install() error               { return e.installErr }
func (e errService) Uninstall() error             { return e.uninstallErr }

func TestManagerAndDownloaderErrorPaths(t *testing.T) {
	dir := t.TempDir()
	info := PlatformInfo{
		OS:        "linux",
		Arch:      "amd64",
		Asset:     "jellyfin-rpc-x86_64-linux",
		BinPath:   filepath.Join(dir, "bin", "jellyfin-rpc"),
		ConfigDir: filepath.Join(dir, "cfg"),
	}
	var out bytes.Buffer
	wiz := NewConfigWizard(strings.NewReader(""), &out)

	// Install download failure
	m1 := NewManager(info, errDownloader{}, errService{}, wiz, &out)
	if err := m1.Install(InstallOptions{Yes: true}); err == nil {
		t.Fatal("expected Install download error")
	}
	// Install service failure
	m2 := NewManager(info, &fakeDownloader{}, errService{installErr: os.ErrPermission}, wiz, &out)
	if err := m2.Install(InstallOptions{Yes: true}); err == nil {
		t.Fatal("expected Install service error")
	}
	// Update with no existing service (restarted == false)
	m3 := NewManager(info, &fakeDownloader{}, errService{startFound: false}, wiz, &out)
	if err := m3.Update(UpdateOptions{}); err != nil {
		t.Fatalf("Update(no service): %v", err)
	}
	// Update service start error
	m4 := NewManager(info, &fakeDownloader{}, errService{startFound: true, startErr: os.ErrPermission}, wiz, &out)
	if err := m4.Update(UpdateOptions{}); err == nil {
		t.Fatal("expected Update start error")
	}
	// Update download error
	m5 := NewManager(info, errDownloader{}, errService{}, wiz, &out)
	if err := m5.Update(UpdateOptions{}); err == nil {
		t.Fatal("expected Update download error")
	}
	// Uninstall error
	m6 := NewManager(info, &fakeDownloader{}, errService{uninstallErr: os.ErrPermission}, wiz, &out)
	if err := m6.Uninstall(false); err == nil {
		t.Fatal("expected Uninstall error")
	}
	// Downloader with default Client == nil + blocked parent path
	blocker := filepath.Join(dir, "file-not-dir")
	_ = os.WriteFile(blocker, []byte("x"), 0o600)
	dl := &HTTPDownloader{}
	if err := dl.Download("http://127.0.0.1:1/x", filepath.Join(blocker, "child"), false); err == nil {
		t.Fatal("expected MkdirAll error")
	}
}
