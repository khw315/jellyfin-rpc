package main

import (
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
	"github.com/khw315/jellyfin-rpc/pkg/jellyfinrpc"
)

type stubPresence struct{}

func (s *stubPresence) Connect() error                       { return nil }
func (s *stubPresence) Reconnect() error                     { return nil }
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
			defer conn.CloseNow()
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

	origURL, origPrefix := latestReleaseURL, releaseTagPrefix
	t.Cleanup(func() {
		latestReleaseURL = origURL
		releaseTagPrefix = origPrefix
	})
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
