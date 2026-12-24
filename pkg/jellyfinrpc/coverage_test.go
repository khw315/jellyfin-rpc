package jellyfinrpc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/khw315/jellyfin-rpc/internal/discordipc"
	"github.com/khw315/jellyfin-rpc/internal/imgproc"
)

type failingSource struct {
	mockSource
	sessionsErr error
	foldersErr  error
}

func (f *failingSource) Sessions() ([]RawSession, error) {
	if f.sessionsErr != nil {
		return nil, f.sessionsErr
	}
	return f.mockSource.Sessions()
}

func (f *failingSource) VirtualFolders() ([]VirtualFolder, error) {
	if f.foldersErr != nil {
		return nil, f.foldersErr
	}
	return f.mockSource.VirtualFolders()
}

func makeTinyPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(0, 0, color.RGBA{R: 255, G: 0, B: 0, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func TestJellyfinHTTPClient(t *testing.T) {
	if _, err := NewJellyfinHTTPClient("://bad", "k", false); err == nil {
		t.Fatal("expected error for invalid url")
	}

	pngBytes := makeTinyPNG(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Emby-Token") != "secret" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/Sessions":
			_, _ = w.Write([]byte(`[{"UserName":"alice","DeviceName":"Web"}]`))
		case "/Library/VirtualFolders":
			_, _ = w.Write([]byte(`[{"Name":"Movies","Locations":["/media/movies"]}]`))
		case "/Items/missing/Images/Primary":
			_, _ = w.Write([]byte(`Item missing does not have an image of type Primary.`))
		case "/Items/ok1/Images/Primary":
			_, _ = w.Write(pngBytes)
		case "/bad":
			http.Error(w, "boom", http.StatusInternalServerError)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client, err := NewJellyfinHTTPClient(srv.URL, "secret", true)
	if err != nil {
		t.Fatalf("NewJellyfinHTTPClient: %v", err)
	}

	sessions, err := client.Sessions()
	if err != nil || len(sessions) != 1 || sessions[0].UserName != "alice" {
		t.Fatalf("Sessions() = %v, %v", sessions, err)
	}

	folders, err := client.VirtualFolders()
	if err != nil || len(folders) != 1 || folders[0].Name != "Movies" {
		t.Fatalf("VirtualFolders() = %v, %v", folders, err)
	}

	imgURL, err := client.PrimaryImageURL([]string{"", "missing", "ok1"})
	if err != nil || !strings.HasSuffix(imgURL, "/Items/ok1/Images/Primary") {
		t.Fatalf("PrimaryImageURL() = %q, %v", imgURL, err)
	}

	if _, err := client.PrimaryImageURL([]string{"missing"}); !errors.Is(err, ErrNoImage) {
		t.Fatalf("expected ErrNoImage, got %v", err)
	}

	raw, err := client.DownloadImage(imgURL)
	if err != nil || !bytes.Equal(raw, pngBytes) {
		t.Fatalf("DownloadImage() len=%d, err=%v", len(raw), err)
	}

	if _, err := client.DownloadImage(srv.URL + "/bad"); err == nil {
		t.Fatal("expected error for HTTP 500 DownloadImage")
	}

	unauth, _ := NewJellyfinHTTPClient(srv.URL, "wrong", false)
	if _, err := unauth.Sessions(); err == nil {
		t.Fatal("expected HTTP error on Sessions")
	}
	if _, err := unauth.VirtualFolders(); err == nil {
		t.Fatal("expected HTTP error on VirtualFolders")
	}
	if _, err := unauth.PrimaryImageURL([]string{"ok1"}); !errors.Is(err, ErrNoImage) {
		t.Fatalf("expected ErrNoImage on HTTP 401 PrimaryImageURL, got %v", err)
	}

	badJSONSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`not-json`))
	}))
	defer badJSONSrv.Close()
	badClient, _ := NewJellyfinHTTPClient(badJSONSrv.URL, "secret", false)
	if _, err := badClient.Sessions(); err == nil {
		t.Fatal("expected decode error on Sessions")
	}
	if _, err := badClient.VirtualFolders(); err == nil {
		t.Fatal("expected decode error on VirtualFolders")
	}
}

func TestImgurHostResolveAndUpload(t *testing.T) {
	pngBytes := makeTinyPNG(t)
	uploads := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uploads++
		if r.Header.Get("Authorization") != "Client-ID cid123" {
			http.Error(w, "bad auth", http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]string{"link": "https://i.imgur.com/abc123.png"},
		})
	}))
	defer srv.Close()

	src := &mockSource{
		imgURL:   "http://jf/Items/item1/Images/Primary",
		imgBytes: pngBytes,
	}
	cachePath := filepath.Join(t.TempDir(), "urls.json")
	host := &ImgurHost{
		Source:     src,
		ClientID:   "cid123",
		CachePath:  cachePath,
		Processor:  imgproc.NewProcessor(imgproc.DefaultOptions()),
		Endpoint:   srv.URL,
		HTTPClient: srv.Client(),
	}
	sess := &Session{
		ItemID:         "item1",
		NowPlayingItem: NowPlayingItem{ID: "track1", MediaType: MediaTypeMusic},
	}

	got, err := host.Resolve(sess)
	if err != nil || got != "https://i.imgur.com/abc123.png" {
		t.Fatalf("first Resolve() = %q, %v", got, err)
	}
	if uploads != 1 {
		t.Fatalf("expected 1 upload, got %d", uploads)
	}

	got2, err := host.Resolve(sess)
	if err != nil || got2 != got || uploads != 1 {
		t.Fatalf("cached Resolve() = %q, %v (uploads=%d)", got2, err, uploads)
	}

	badSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":{"link":"not a url"}}`))
	}))
	defer badSrv.Close()
	badHost := &ImgurHost{
		Source:     src,
		ClientID:   "cid123",
		CachePath:  filepath.Join(t.TempDir(), "bad.json"),
		Endpoint:   badSrv.URL,
		HTTPClient: badSrv.Client(),
	}
	if _, err := badHost.Resolve(sess); err == nil {
		t.Fatal("expected error for invalid imgur link")
	}

	// CatboxHost & LitterboxHost error / cache paths
	cbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("not-a-valid-url"))
	}))
	defer cbSrv.Close()
	cbHost := &CatboxHost{
		Source:     src,
		UserHash:   "u123",
		CachePath:  filepath.Join(t.TempDir(), "cb.json"),
		Endpoint:   cbSrv.URL,
		HTTPClient: cbSrv.Client(),
	}
	if _, err := cbHost.Resolve(sess); err == nil {
		t.Fatal("expected catbox invalid response error")
	}
	lbHost := &LitterboxHost{
		Source:     &mockSource{}, // no image -> PrimaryImageURL fails
		CachePath:  filepath.Join(t.TempDir(), "lb.json"),
		Endpoint:   cbSrv.URL,
		HTTPClient: cbSrv.Client(),
	}
	if _, err := lbHost.Resolve(sess); err == nil {
		t.Fatal("expected litterbox ErrNoImage error")
	}

	// Non-2xx status codes on Imgur and Catbox must fail cleanly
	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "rate limited", http.StatusTooManyRequests)
	}))
	defer errSrv.Close()
	errImgur := &ImgurHost{Source: src, ClientID: "c", CachePath: filepath.Join(t.TempDir(), "ei.json"), Endpoint: errSrv.URL, HTTPClient: errSrv.Client()}
	if _, err := errImgur.Resolve(sess); err == nil {
		t.Fatal("expected Imgur HTTP 429 error")
	}
	errCatbox := &CatboxHost{Source: src, CachePath: filepath.Join(t.TempDir(), "ec.json"), Endpoint: errSrv.URL, HTTPClient: errSrv.Client()}
	if _, err := errCatbox.Resolve(sess); err == nil {
		t.Fatal("expected Catbox HTTP 429 error")
	}
}

type countingImageHost struct {
	calls int
}

func (h *countingImageHost) Resolve(s *Session) (string, error) {
	h.calls++
	return "https://img.example.com/" + s.ItemID + ".png", nil
}

func TestClientCachesImageURLPerItem(t *testing.T) {
	pres := &mockPresence{}
	host := &countingImageHost{}
	c, err := NewClientBuilder().
		URL("http://localhost:8096").
		APIKey("k").
		Username("alice").
		ShowImages(true).
		WithPresence(pres).
		WithSource(&mockSource{}).
		WithImageHost(host).
		Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	pos := int64(10_000_000)
	run := int64(60_000_000)
	makeSess := func(id, name string) []RawSession {
		return []RawSession{{
			UserName:       "alice",
			NowPlayingItem: &NowPlayingItem{ID: id, Name: name, MediaType: MediaTypeMovie, RunTimeTicks: &run},
			PlayState:      &PlayState{PositionTicks: &pos},
		}}
	}

	if _, _, err := c.SetActivityFromSessions(makeSess("m1", "Matrix")); err != nil {
		t.Fatalf("first call: %v", err)
	}
	if _, _, err := c.SetActivityFromSessions(makeSess("m1", "Matrix")); err != nil {
		t.Fatalf("second call: %v", err)
	}
	if host.calls != 1 {
		t.Fatalf("expected 1 image resolution for repeated item m1, got %d", host.calls)
	}
	if _, _, err := c.SetActivityFromSessions(makeSess("m2", "Inception")); err != nil {
		t.Fatalf("item change call: %v", err)
	}
	if host.calls != 2 {
		t.Fatalf("expected 2 image resolutions after switching to m2, got %d", host.calls)
	}
}

func TestFormattersAndTypes(t *testing.T) {
	ab := AudioBookFormatter{StatusDisplayType: StatusTypeName}.Format(&Session{
		NowPlayingItem: NowPlayingItem{
			Name:    "Chapter 1",
			Album:   "Dune",
			Artists: []string{"Frank Herbert"},
			Genres:  []string{"Sci-Fi"},
		},
	})
	if ab.Details != "Dune" || ab.State != "By Frank Herbert - Sci-Fi" {
		t.Fatalf("AudioBookFormatter = %+v", ab)
	}

	ltv := LiveTVFormatter{StatusDisplayType: StatusTypeDetails}.Format(&Session{
		NowPlayingItem: NowPlayingItem{Name: "CNN Live"},
	})
	if ltv.Details != "CNN Live" || ltv.State != "Live TV" {
		t.Fatalf("LiveTVFormatter = %+v", ltv)
	}

	def := DefaultFormatter{StatusDisplayType: StatusTypeState}.Format(&Session{
		NowPlayingItem: NowPlayingItem{Name: "Clip", Genres: []string{"Action", "Comedy"}},
	})
	if def.Details != "Clip" || def.State != "Action, Comedy" {
		t.Fatalf("DefaultFormatter = %+v", def)
	}

	if got := sanitizeDisplayFormat(" {sep} {sep} a {sep}{sep} b {sep} "); got != "a {sep} b" {
		t.Fatalf("sanitizeDisplayFormat = %q", got)
	}

	long := strings.Repeat("a", 150)
	if clamped := clampDiscordText(long); len(clamped) != 128 {
		t.Fatalf("clampDiscordText len=%d", len(clamped))
	}
	if short := clampDiscordText("hi"); len(short) <= 2 {
		t.Fatalf("clampDiscordText short=%q", short)
	}

	for _, tc := range []struct {
		in   string
		want StatusType
		ok   bool
	}{
		{"name", StatusTypeName, true},
		{"state", StatusTypeState, true},
		{"details", StatusTypeDetails, true},
		{"invalid", StatusTypeName, false},
	} {
		got, err := ParseStatusType(tc.in)
		if (err == nil) != tc.ok || (tc.ok && got != tc.want) {
			t.Errorf("ParseStatusType(%q) = %v, %v", tc.in, got, err)
		}
	}
	if StatusTypeName.toIPC() != discordipc.StatusDisplayName ||
		StatusTypeState.toIPC() != discordipc.StatusDisplayState ||
		StatusTypeDetails.toIPC() != discordipc.StatusDisplayDetails {
		t.Fatal("unexpected toIPC mapping")
	}

	for _, raw := range []string{"Book", "AudioBook", "LiveTv", "TvChannel", "SomethingElse"} {
		_ = ParseMediaType(raw)
	}

	emptyRaw := &RawSession{}
	if emptyRaw.IsValid() {
		t.Fatal("empty RawSession should be invalid")
	}
	musicRaw := &RawSession{
		NowPlayingItem: &NowPlayingItem{ID: "t1", AlbumID: "alb1", MediaType: MediaTypeMusic},
		PlayState:      &PlayState{},
	}
	if !musicRaw.IsValid() {
		t.Fatal("music RawSession should be valid")
	}
	if built := musicRaw.Build(); built.ItemID != "alb1" {
		t.Fatalf("Build().ItemID = %q, want alb1", built.ItemID)
	}
}

func TestClientBuilderLifecycleAndOptions(t *testing.T) {
	pres := &mockPresence{}
	src := &failingSource{
		foldersErr: errors.New("folders unavailable"),
	}
	imgSize := uint32(512)
	cornerRadius := float32(16)
	c, err := NewClientBuilder().
		URL("http://localhost:8096").
		ClientID("12345").
		APIKey("key").
		SelfSigned(true).
		Usernames([]string{"alice", "bob"}).
		MusicSeparator(" • ").
		MusicDisplay(DisplayFormatFromSlice([]string{"artists", "album"})).
		MusicStatusType(StatusTypeState).
		MoviesSeparator(" | ").
		MoviesDisplay(DisplayFormatFromSlice([]string{"genres", "year"})).
		MoviesStatusType(StatusTypeDetails).
		EpisodesSeparator(" - ").
		EpisodesDisplay(DisplayFormatFromSlice([]string{"season", "episode"})).
		EpisodesStatusType(StatusTypeName).
		BlacklistMediaTypes([]MediaType{MediaTypeBook}).
		BlacklistLibraries([]string{"Private"}).
		ShowImages(true).
		UseImgur(true).
		ImgurClientID("cid").
		ImgurURLsPath(filepath.Join(t.TempDir(), "imgur.json")).
		UseCatbox(true).
		CatboxUserHash("hash").
		CatboxURLsPath(filepath.Join(t.TempDir(), "catbox.json")).
		UseLitterbox(true).
		LitterboxURLsPath(filepath.Join(t.TempDir(), "litterbox.json")).
		ProcessImages(true).
		ImageSize(&imgSize).
		ImageBackground(true).
		ImageBackgroundBlur(12).
		ImageCornerRadius(&cornerRadius).
		LargeImageText("Jellyfin").
		WithPresence(pres).
		WithSource(src).
		WithImageHost(&DirectImageHost{Source: src}).
		Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if err := c.Connect(); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if err := c.Reconnect(); err != nil {
		t.Fatalf("Reconnect: %v", err)
	}
	if err := c.ClearActivity(); err != nil {
		t.Fatalf("ClearActivity: %v", err)
	}
	if c.Presence() != pres {
		t.Fatal("Presence() mismatch")
	}
	if err := c.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	bl := NewBlacklist([]MediaType{MediaTypeBook}, []string{"Private"})
	bl.EnsureLoaded(src)
	if !bl.IsBlocked(&NowPlayingItem{MediaType: MediaTypeBook, Path: "/any/path"}) {
		t.Fatal("expected MediaTypeBook to be blocked")
	}
}

func TestWebSocketWatcherProbeAndSchemes(t *testing.T) {
	if _, err := NewWebSocketWatcher("://bad", "k", false); err == nil {
		t.Fatal("expected invalid url error")
	}
	if _, err := NewWebSocketWatcher("ftp://example.com", "k", false); err == nil {
		t.Fatal("expected unsupported scheme error")
	}
	wHTTPS, err := NewWebSocketWatcher("https://jf.example.com", "k", true)
	if err != nil || !strings.HasPrefix(wHTTPS.wsURL, "wss://") {
		t.Fatalf("https watcher = %v, %v", wHTTPS, err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.CloseNow() }()
		_, _, _ = conn.Read(r.Context())
	}))
	defer srv.Close()

	watcher, err := NewWebSocketWatcher(srv.URL, "secret", false)
	if err != nil {
		t.Fatalf("NewWebSocketWatcher: %v", err)
	}
	if err := watcher.Probe(context.Background()); err != nil {
		t.Fatalf("Probe failed: %v", err)
	}

	srv.Close()
	err = watcher.Probe(context.Background())
	if err == nil {
		t.Fatal("expected Probe to fail on closed server")
	}
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("Probe error leaked api_key: %v", err)
	}

	// Verify Client.SetActivity wraps Jellyfin session errors with ErrJellyfinRequest
	failSrc := &failingSource{sessionsErr: errors.New("connection refused")}
	cFail, _ := NewClientBuilder().URL("http://localhost:8096").APIKey("k").Username("alice").WithPresence(&mockPresence{}).WithSource(failSrc).Build()
	if _, err := cFail.SetActivity(); !errors.Is(err, ErrJellyfinRequest) {
		t.Fatalf("expected ErrJellyfinRequest, got %v", err)
	}

	// Cover WebSocketWatcher.Run reconnect/backoff cancellation path
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	watcher.Run(ctx, nil, nil)

	// Cover redactErr with nil and URL-escaped special characters
	wSpecial, err := NewWebSocketWatcher("http://127.0.0.1:1", "tok+en/1=2", false)
	if err != nil {
		t.Fatalf("NewWebSocketWatcher(special): %v", err)
	}
	if wSpecial.redactErr(nil) != "" {
		t.Fatal("expected empty string for nil error")
	}
	if got := wSpecial.redactErr(errors.New("url?api_key=tok%2Ben%2F1%3D2")); strings.Contains(got, "tok") {
		t.Fatalf("escaped apiKey was not redacted: %q", got)
	}
}

func TestClientImageFallbackAndEquivalentDiffs(t *testing.T) {
	pres := &mockPresence{}
	src := &mockSource{} // no imgURL -> PrimaryImageURL returns ErrNoImage
	c, err := NewClientBuilder().
		URL("http://localhost:8096").
		APIKey("k").
		Username("alice").
		ShowImages(true).
		WithPresence(pres).
		WithSource(src).
		WithImageHost(&DirectImageHost{Source: src}).
		Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	pos := int64(10_000_000)
	run := int64(60_000_000)
	sessions := []RawSession{{
		UserName: "alice",
		NowPlayingItem: &NowPlayingItem{
			ID:           "m1",
			Name:         "Inception",
			MediaType:    MediaTypeMovie,
			RunTimeTicks: &run,
		},
		PlayState: &PlayState{PositionTicks: &pos},
	}}
	if _, _, err := c.SetActivityFromSessions(sessions); err != nil {
		t.Fatalf("SetActivityFromSessions: %v", err)
	}

	// Cover activitySnapshot.equivalent() branches
	s1 := activitySnapshot{details: "A", state: "S", playKind: PlayTimePlaying, startUnix: 100}
	s2 := activitySnapshot{details: "A", state: "S", playKind: PlayTimePlaying, startUnix: 102}
	s3 := activitySnapshot{details: "A", state: "S", playKind: PlayTimePlaying, startUnix: 90}
	s4 := activitySnapshot{details: "B", state: "S", playKind: PlayTimePaused}
	if !s1.equivalent(s2) {
		t.Fatal("expected snapshots within 3s to be equivalent")
	}
	if s1.equivalent(s3) {
		t.Fatal("expected snapshots >3s apart to differ")
	}
	if s1.equivalent(s4) {
		t.Fatal("expected different details to differ")
	}
	if !s4.equivalent(activitySnapshot{details: "B", state: "S", playKind: PlayTimePaused}) {
		t.Fatal("expected identical paused snapshots to be equivalent")
	}
}

func TestResolveBuildVersion(t *testing.T) {
	cases := []struct {
		current, mod, want string
	}{
		{"2.4.4", "v2.4.3", "2.4.4"},
		{"dev", "v2.4.3", "2.4.3"},
		{"", "v2.5.0-rc.1", "2.5.0-rc.1"},
		{"dev", "(devel)", "dev"},
		{"dev", "", "dev"},
	}
	for _, tc := range cases {
		if got := resolveBuildVersion(tc.current, tc.mod); got != tc.want {
			t.Errorf("resolveBuildVersion(%q, %q) = %q, want %q", tc.current, tc.mod, got, tc.want)
		}
	}
}
