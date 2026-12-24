package main

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/khw315/jellyfin-rpc/internal/discordipc"
	"github.com/khw315/jellyfin-rpc/internal/installer"
	"github.com/khw315/jellyfin-rpc/pkg/jellyfinrpc"
)

type stubPresence struct {
	reconnects int
}

func (s *stubPresence) Connect() error                       { return nil }
func (s *stubPresence) Reconnect() error                     { s.reconnects++; return nil }
func (s *stubPresence) Close() error                         { return nil }
func (s *stubPresence) ClearActivity() error                 { return nil }
func (s *stubPresence) SetActivity(discordipc.Activity) error { return nil }

func TestDefaultPaths(t *testing.T) {
	cfgPath, err := getConfigPath()
	if err != nil || !strings.HasSuffix(cfgPath, "main.json") {
		t.Fatalf("getConfigPath() = %q, %v", cfgPath, err)
	}
	urlsPath, err := getURLsPath()
	if err != nil || !strings.HasSuffix(urlsPath, "urls.json") {
		t.Fatalf("getURLsPath() = %q, %v", urlsPath, err)
	}
}

func TestInitLoggerAndAppID(t *testing.T) {
	for _, lvl := range []string{"trace", "debug", "warn", "error", "off", "info"} {
		initLogger(lvl)
	}
	t.Setenv("JELLYFIN_RPC_LOG", "debug")
	initLogger("info")
	t.Setenv("JELLYFIN_RPC_LOG", "")
	t.Setenv("RUST_LOG", "warn")
	initLogger("info")

	if got := appIDOf(Config{}); got != "1053747938519679018" {
		t.Fatalf("default appIDOf = %q", got)
	}
	custom := "999888777"
	if got := appIDOf(Config{Discord: DiscordConfig{ApplicationID: &custom}}); got != custom {
		t.Fatalf("custom appIDOf = %q", got)
	}
}

func TestRetryWithBackoff(t *testing.T) {
	if err := retryWithBackoff(context.Background(), "succeed", func() error { return nil }); err != nil {
		t.Fatalf("expected nil, got %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := retryWithBackoff(ctx, "fail", func() error { return errors.New("boom") }); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	// Cover 2nd-attempt debug log and eventual success
	attempts := 0
	if err := retryWithBackoff(context.Background(), "recover", func() error {
		attempts++
		if attempts < 2 {
			return errors.New("transient")
		}
		return nil
	}); err != nil || attempts != 2 {
		t.Fatalf("expected recovery on attempt 2, got attempts=%d err=%v", attempts, err)
	}
}

func TestBuildClientAllOptions(t *testing.T) {
	appID := "123456"
	imgurID := "img-cid"
	catboxHash := "cb-hash"
	sep := " | "
	st := jellyfinrpc.StatusTypeDetails
	disp := jellyfinrpc.DisplayFormatFromSlice([]string{"genres", "year"})

	conf := Config{
		Jellyfin: JellyfinConfig{
			URL:              "http://localhost:8096",
			APIKey:           "secret",
			Usernames:        []string{"alice"},
			SelfSignedCert:   true,
			WhitelistDevices: []string{"TV"},
			Music:            DisplayConfig{Display: &disp, Separator: &sep, StatusDisplayType: &st},
			Movies:           DisplayConfig{Display: &disp, Separator: &sep, StatusDisplayType: &st},
			Episodes:         DisplayConfig{Display: &disp, Separator: &sep, StatusDisplayType: &st},
			Blacklist: BlacklistConfig{
				MediaTypes: []jellyfinrpc.MediaType{jellyfinrpc.MediaTypeBook},
				Libraries:  []string{"Private"},
				Devices:    []string{"Phone"},
			},
		},
		Discord: DiscordConfig{
			ApplicationID:     &appID,
			ShowPaused:        true,
			PauseTimeout:      30,
			StatusDisplayType: &st,
			HasButtons:        true,
			Buttons:           []jellyfinrpc.Button{{Name: "Site", URL: "https://example.com"}},
		},
		Imgur:  ImgurConfig{ClientID: &imgurID},
		Catbox: CatboxConfig{UserHash: &catboxHash},
		Images: ImagesConfig{EnableImages: true, CatboxImages: true},
	}

	c, err := buildClient(conf, filepath.Join(t.TempDir(), "urls.json"), &stubPresence{}, "2.5.0")
	if err != nil || c == nil {
		t.Fatalf("buildClient() = %v, %v", c, err)
	}

	// Also exercise default episode display branch (Episodes.Display == nil)
	conf.Jellyfin.Episodes.Display = nil
	if _, err := buildClient(conf, filepath.Join(t.TempDir(), "urls.json"), &stubPresence{}, ""); err != nil {
		t.Fatalf("buildClient(default episodes) = %v", err)
	}
}

func TestFileModTimeAndSubcommands(t *testing.T) {
	if !fileModTime(filepath.Join(t.TempDir(), "missing")).IsZero() {
		t.Fatal("expected zero modtime for missing file")
	}
	f := filepath.Join(t.TempDir(), "f.txt")
	_ = os.WriteFile(f, []byte("hi"), 0o600)
	if fileModTime(f).IsZero() {
		t.Fatal("expected non-zero modtime for existing file")
	}

	if handled, _ := maybeRunSubcommand(nil); handled {
		t.Fatal("empty args should not be handled")
	}
	if handled, _ := maybeRunSubcommand([]string{"--version"}); handled {
		t.Fatal("flag should not be handled as subcommand")
	}
}

func TestStartWSWatcherAndRunCheck(t *testing.T) {
	var connected atomic.Bool
	wsCh := make(chan []jellyfinrpc.RawSession, 1)

	// Realtime disabled
	cancel := startWSWatcher(context.Background(), Config{Jellyfin: JellyfinConfig{Realtime: false}}, wsCh, &connected)
	cancel()

	// Invalid URL
	cancel = startWSWatcher(context.Background(), Config{Jellyfin: JellyfinConfig{Realtime: true, URL: "://bad"}}, wsCh, &connected)
	cancel()

	// Live mock Jellyfin HTTP + WebSocket server
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/Sessions":
			_, _ = w.Write([]byte(`[]`))
		case "/socket":
			conn, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer func() { _ = conn.CloseNow() }()
			_, _, _ = conn.Read(r.Context()) // SessionsStart
			_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"MessageType":"Sessions","Data":[{"UserName":"alice"}]}`))
			time.Sleep(50 * time.Millisecond)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	ctx, stop := context.WithCancel(context.Background())
	cancel = startWSWatcher(ctx, Config{Jellyfin: JellyfinConfig{Realtime: true, URL: srv.URL, APIKey: "k"}}, wsCh, &connected)
	select {
	case sessions := <-wsCh:
		if len(sessions) != 1 || sessions[0].UserName != "alice" {
			t.Fatalf("unexpected ws sessions: %+v", sessions)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for ws sessions")
	}
	cancel()
	stop()

	// runCheck with missing config
	if code := runCheck(filepath.Join(t.TempDir(), "nope.json")); code != 1 {
		t.Fatalf("runCheck(missing) = %d, want 1", code)
	}

	// runCheck with valid config against mock server
	cfgPath := filepath.Join(t.TempDir(), "main.json")
	cfgJSON := `{"jellyfin":{"url":"` + srv.URL + `","api_key":"k","username":"alice","realtime":true}}`
	_ = os.WriteFile(cfgPath, []byte(cfgJSON), 0o600)
	_ = runCheck(cfgPath) // Discord may or may not be running locally; exercises HTTP + WS + IPC check paths.
}

func TestCheckLatestVersion(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/releases/latest" {
			http.Redirect(w, r, "/releases/tag/v99.0.0", http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	origURL, origPrefix, origVer := latestReleaseURL, releaseTagPrefix, jellyfinrpc.Version
	t.Cleanup(func() {
		latestReleaseURL = origURL
		releaseTagPrefix = origPrefix
		jellyfinrpc.Version = origVer
	})
	jellyfinrpc.Version = "2.4.3"
	latestReleaseURL = srv.URL + "/releases/latest"
	releaseTagPrefix = srv.URL + "/releases/tag/"

	if got := checkLatestVersion(""); got != "99.0.0" {
		t.Fatalf("checkLatestVersion() = %q, want 99.0.0", got)
	}
	if got := checkLatestVersion("99.0.0"); got != "99.0.0" {
		t.Fatalf("checkLatestVersion(same) = %q, want 99.0.0", got)
	}

	srv.Close()
	if got := checkLatestVersion(""); got != "" {
		t.Fatalf("checkLatestVersion(closed) = %q, want empty", got)
	}
}

type noopDownloader struct{ fail bool }

func (d *noopDownloader) Download(_, dest string, _ bool) error {
	if d.fail {
		return errors.New("download failed")
	}
	_ = os.MkdirAll(filepath.Dir(dest), 0o755)
	return os.WriteFile(dest, []byte("ok"), 0o600)
}

type noopService struct{ fail bool }

func (s *noopService) Stop() error                  { return nil }
func (s *noopService) StartExisting() (bool, error) { return true, nil }
func (s *noopService) Install() error               { return nil }
func (s *noopService) Uninstall() error {
	if s.fail {
		return errors.New("uninstall failed")
	}
	return nil
}

func TestParseArgsHandleActivityAndDispatchSubcommand(t *testing.T) {
	parsed := parseArgsFrom([]string{"-c", "/tmp/main.json", "-i", "/tmp/urls.json", "-t", "5", "-v", "debug", "--check", "-V"})
	if parsed.configPath != "/tmp/main.json" || parsed.imageURLs != "/tmp/urls.json" || parsed.waitTime != 5 || !parsed.checkMode || !parsed.showVersion {
		t.Fatalf("unexpected parsed args: %+v", parsed)
	}

	pres := &stubPresence{}
	c, err := jellyfinrpc.NewClientBuilder().
		URL("http://localhost:8096").
		APIKey("k").
		Username("alice").
		WithPresence(pres).
		Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	var playing string
	var jfErrLogged bool
	if !handleActivityResult(context.Background(), c, &playing, &jfErrLogged, "Watching Matrix", nil) || playing != "Watching Matrix" {
		t.Fatalf("playing = %q", playing)
	}
	if !handleActivityResult(context.Background(), c, &playing, &jfErrLogged, "", jellyfinrpc.ErrContentBlacklist) || playing != "" {
		t.Fatalf("blacklist error should clear active playing and keep running, got playing=%q", playing)
	}
	// Jellyfin HTTP errors must NOT reconnect Discord IPC and must deduplicate logs
	if !handleActivityResult(context.Background(), c, &playing, &jfErrLogged, "", jellyfinrpc.ErrJellyfinRequest) || !jfErrLogged {
		t.Fatal("expected jellyfin error to set jfErrLogged=true and keep running")
	}
	if !handleActivityResult(context.Background(), c, &playing, &jfErrLogged, "", jellyfinrpc.ErrJellyfinRequest) {
		t.Fatal("expected repeated jellyfin error to keep running")
	}
	if pres.reconnects != 0 {
		t.Fatalf("expected 0 Discord reconnects on Jellyfin HTTP error, got %d", pres.reconnects)
	}
	// Recovery clears jfErrLogged
	if !handleActivityResult(context.Background(), c, &playing, &jfErrLogged, "Watching Matrix", nil) || jfErrLogged || playing != "Watching Matrix" {
		t.Fatalf("recovery failed: playing=%q jfErrLogged=%v", playing, jfErrLogged)
	}
	if !handleActivityResult(context.Background(), c, &playing, &jfErrLogged, "", nil) || playing != "" {
		t.Fatalf("expected cleared playing, got %q", playing)
	}
	// Genuine Discord IPC error MUST trigger Reconnect()
	if !handleActivityResult(context.Background(), c, &playing, &jfErrLogged, "", errors.New("broken pipe")) || pres.reconnects != 1 {
		t.Fatalf("expected 1 Discord reconnect on IPC error, got %d", pres.reconnects)
	}

	dir := t.TempDir()
	info := installer.PlatformInfo{
		OS:        "linux",
		Arch:      "amd64",
		Asset:     "jellyfin-rpc-x86_64-linux",
		BinPath:   filepath.Join(dir, "bin", "jellyfin-rpc"),
		ConfigDir: filepath.Join(dir, "cfg"),
	}
	var out, errOut bytes.Buffer
	dl := &noopDownloader{}
	svc := &noopService{}
	mgr := installer.NewManager(info, dl, svc, installer.NewConfigWizard(strings.NewReader(""), &out), &out)

	if handled, code := dispatchSubcommand([]string{"install", "--yes"}, mgr, &errOut); !handled || code != 0 {
		t.Fatalf("dispatch install = %v, %d", handled, code)
	}
	if handled, code := dispatchSubcommand([]string{"update", "--version", "v2.4.0"}, mgr, &errOut); !handled || code != 0 {
		t.Fatalf("dispatch update = %v, %d", handled, code)
	}
	if handled, code := dispatchSubcommand([]string{"uninstall", "--purge"}, mgr, &errOut); !handled || code != 0 {
		t.Fatalf("dispatch uninstall = %v, %d", handled, code)
	}
	if handled, _ := dispatchSubcommand([]string{"other"}, mgr, &errOut); handled {
		t.Fatal("unknown subcommand should return handled=false")
	}

	// Failure paths
	dl.fail = true
	svc.fail = true
	if _, code := dispatchSubcommand([]string{"install", "--yes"}, mgr, &errOut); code != 1 {
		t.Fatalf("expected install failure code 1, got %d", code)
	}
	if _, code := dispatchSubcommand([]string{"update"}, mgr, &errOut); code != 1 {
		t.Fatalf("expected update failure code 1, got %d", code)
	}
	if _, code := dispatchSubcommand([]string{"uninstall"}, mgr, &errOut); code != 1 {
		t.Fatalf("expected uninstall failure code 1, got %d", code)
	}
}

func TestReloadConfigIfChanged(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "main.json")
	urlsPath := filepath.Join(dir, "urls.json")
	valid := `{"jellyfin":{"url":"http://localhost:8096","api_key":"k","username":"alice","realtime":false}}`
	_ = os.WriteFile(cfgPath, []byte(valid), 0o600)

	conf, err := LoadConfig(cfgPath)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	client, err := buildClient(conf, urlsPath, &stubPresence{}, "")
	if err != nil {
		t.Fatalf("buildClient: %v", err)
	}
	var wsConnected atomic.Bool
	wsCh := make(chan []jellyfinrpc.RawSession, 1)
	st := &runtimeState{
		conf:             conf,
		client:           client,
		lastModTime:      fileModTime(cfgPath),
		currentAppID:     appIDOf(conf),
		currentlyPlaying: "Song",
		wsCancel:         func() {},
	}

	// Unchanged modTime -> no-op
	if !reloadConfigIfChanged(context.Background(), cfgPath, urlsPath, "", wsCh, &wsConnected, st) {
		t.Fatal("expected true on unchanged config")
	}

	// Invalid JSON -> warn and keep previous config
	st.lastModTime = time.Time{}
	_ = os.WriteFile(cfgPath, []byte(`{bad json`), 0o600)
	if !reloadConfigIfChanged(context.Background(), cfgPath, urlsPath, "", wsCh, &wsConnected, st) {
		t.Fatal("expected true on invalid config reload")
	}

	// Valid reload with same AppID -> reuses presence and resets currentlyPlaying
	st.lastModTime = time.Time{}
	_ = os.WriteFile(cfgPath, []byte(valid), 0o600)
	if !reloadConfigIfChanged(context.Background(), cfgPath, urlsPath, "", wsCh, &wsConnected, st) {
		t.Fatal("expected true on valid config reload")
	}
	if st.currentlyPlaying != "" {
		t.Fatalf("expected currentlyPlaying reset, got %q", st.currentlyPlaying)
	}

	// Invalid URL in valid JSON -> buildClient fails, keeps previous client
	st.lastModTime = time.Time{}
	_ = os.WriteFile(cfgPath, []byte(`{"jellyfin":{"url":"://bad","api_key":"k","username":"alice"}}`), 0o600)
	if !reloadConfigIfChanged(context.Background(), cfgPath, urlsPath, "", wsCh, &wsConnected, st) {
		t.Fatal("expected true on buildClient error during reload")
	}

	// Verify comma-separated usernames trim whitespace
	trimmedCfg, err := ParseConfig([]byte(`{"jellyfin":{"url":"http://localhost:8096","api_key":"k","username":"alice, bob , "}}`))
	if err != nil || len(trimmedCfg.Jellyfin.Usernames) != 2 || trimmedCfg.Jellyfin.Usernames[1] != "bob" {
		t.Fatalf("unexpected trimmed usernames: %+v, %v", trimmedCfg.Jellyfin.Usernames, err)
	}
}
