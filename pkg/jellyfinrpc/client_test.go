package jellyfinrpc

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/khw315/jellyfin-rpc/internal/discordipc"
)

type mockPresence struct {
	lastActivity *discordipc.Activity
	cleared      bool
}

func (m *mockPresence) Connect() error                         { return nil }
func (m *mockPresence) Reconnect() error                       { return nil }
func (m *mockPresence) Close() error                           { return nil }
func (m *mockPresence) ClearActivity() error                   { m.cleared = true; return nil }
func (m *mockPresence) SetActivity(a discordipc.Activity) error { m.lastActivity = &a; return nil }

type mockSource struct {
	sessions []RawSession
	folders  []VirtualFolder
	imgURL   string
	imgBytes []byte
}

func (m *mockSource) Sessions() ([]RawSession, error)          { return m.sessions, nil }
func (m *mockSource) VirtualFolders() ([]VirtualFolder, error) { return m.folders, nil }
func (m *mockSource) PrimaryImageURL(_ []string) (string, error) {
	if m.imgURL == "" {
		return "", ErrNoImage
	}
	return m.imgURL, nil
}
func (m *mockSource) DownloadImage(_ string) ([]byte, error) { return m.imgBytes, nil }

func ptrI64(v int64) *int64   { return &v }
func ptrI32(v int32) *int32   { return &v }
func ptrF64(v float64) *float64 { return &v }

func TestBuildClientErrors(t *testing.T) {
	if _, err := NewClientBuilder().Build(); !errors.Is(err, ErrMissingRequiredValues) {
		t.Fatalf("expected ErrMissingRequiredValues, got %v", err)
	}
	if _, err := NewClientBuilder().APIKey("a1b2").Username("test").URL("url_without_base.com").Build(); err == nil {
		t.Fatal("expected invalid URL error")
	}
}

func TestMediaTypeParsing(t *testing.T) {
	cases := map[string]MediaType{
		`"Movie"`:     MediaTypeMovie,
		`"audio"`:     MediaTypeMusic,
		`"TvChannel"`: MediaTypeLiveTv,
		`"audiobook"`: MediaTypeAudioBook,
		`"unknown"`:   MediaTypeNone,
	}
	for input, want := range cases {
		var got MediaType
		if err := json.Unmarshal([]byte(input), &got); err != nil || got != want {
			t.Errorf("unmarshal(%s) = (%v, %v), want %v", input, got, err, want)
		}
	}
}

func TestEpisodeMultiRangeAndButtons(t *testing.T) {
	pos := int64(600_000_000)
	run := int64(1_800_000_000)
	src := &mockSource{
		sessions: []RawSession{
			{
				UserName: "alice",
				NowPlayingItem: &NowPlayingItem{
					Name:              "Theme",
					MediaType:         MediaTypeMusic,
					ID:                "theme-1",
					ExtraType:         "ThemeSong",
				},
				PlayState: &PlayState{},
			},
			{
				UserName: "alice",
				NowPlayingItem: &NowPlayingItem{
					Name:              "Pilot",
					SeriesName:        "Severance",
					SeriesID:          "series-1",
					MediaType:         MediaTypeEpisode,
					ID:                "ep-1",
					ParentIndexNumber: ptrI32(1),
					IndexNumber:       ptrI32(1),
					IndexNumberEnd:    ptrI32(3),
					RunTimeTicks:      &run,
					ExternalUrls: []ExternalUrl{
						{Name: "Local", URL: "http://localhost:8096/item"},
						{Name: "IMDb", URL: "https://imdb.com/title/tt11280740"},
						{Name: "TMDB", URL: "https://themoviedb.org/tv/95396"},
					},
				},
				PlayState: &PlayState{PositionTicks: &pos},
			},
		},
		imgURL: "https://jf.example/Items/series-1/Images/Primary",
	}
	pres := &mockPresence{}
	client, err := NewClientBuilder().
		Username("alice").
		ShowImages(true).
		Buttons([]Button{{Name: "dynamic", URL: "dynamic"}, {Name: "Site", URL: "https://example.com"}}).
		WithSource(src).
		WithPresence(pres).
		Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	summary, err := client.SetActivity()
	if err != nil {
		t.Fatalf("SetActivity: %v", err)
	}
	if summary != "Severance | S01 - E01-03 Pilot" {
		t.Fatalf("unexpected summary: %q", summary)
	}
	if pres.lastActivity == nil {
		t.Fatal("expected activity to be sent")
	}
	if *pres.lastActivity.Type != discordipc.ActivityTypeWatching {
		t.Fatalf("expected Watching, got %v", *pres.lastActivity.Type)
	}
	if len(pres.lastActivity.Buttons) != 2 || pres.lastActivity.Buttons[0].Label != "IMDb" || pres.lastActivity.Buttons[1].Label != "Site" {
		t.Fatalf("unexpected buttons: %+v", pres.lastActivity.Buttons)
	}
	if pres.lastActivity.Assets.LargeImage != src.imgURL {
		t.Fatalf("unexpected image: %s", pres.lastActivity.Assets.LargeImage)
	}
}

func TestMusicMovieAndBlacklist(t *testing.T) {
	// Music formatting + artists
	s := &Session{
		NowPlayingItem: NowPlayingItem{
			Name:           "Bohemian Rhapsody",
			MediaType:      MediaTypeMusic,
			Artists:        []string{"Queen", "Freddie", "Brian"},
			Genres:         []string{"Rock", "Opera"},
			ProductionYear: ptrI64(1975),
		},
	}
	mf := MusicFormatter{Opts: DisplayOptions{
		Separator: "-",
		Display:   DisplayFormatFromSlice([]string{"genres", "year"}),
	}}
	res := mf.Format(s)
	if res.Details != "Bohemian Rhapsody" || res.State != "By Queen, Freddie and Brian - Rock, Opera - 1975" {
		t.Fatalf("unexpected music format: %+v", res)
	}

	// Movie scores
	ms := &Session{
		NowPlayingItem: NowPlayingItem{
			Name:            "Dune",
			MediaType:       MediaTypeMovie,
			CriticRating:    ptrI64(83),
			CommunityRating: ptrF64(8.0),
		},
	}
	movFmt := MovieFormatter{Opts: DisplayOptions{
		Separator: "|",
		Display:   DisplayFormatFromCSV("critic-score, community-score"),
	}}
	mres := movFmt.Format(ms)
	if mres.State != "🍅 83/100 | ⭐ 8.0/10" {
		t.Fatalf("unexpected movie state: %q", mres.State)
	}

	// Blacklist library path check
	src := &mockSource{
		folders: []VirtualFolder{{Name: "Anime", Locations: []string{"/media/anime"}}},
	}
	bl := NewBlacklist([]MediaType{MediaTypeLiveTv}, []string{"Anime"})
	bl.EnsureLoaded(src)
	if !bl.IsBlocked(&NowPlayingItem{MediaType: MediaTypeMovie, Path: "/media/anime/akira.mkv"}) {
		t.Fatal("expected library path to be blacklisted")
	}
	if !bl.IsBlocked(&NowPlayingItem{MediaType: MediaTypeLiveTv}) {
		t.Fatal("expected LiveTv media type to be blacklisted")
	}
}

func TestLitterboxCacheAndExpiry(t *testing.T) {
	uploads := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uploads++
		_, _ = w.Write([]byte("https://litter.catbox.moe/abc123.jpg"))
	}))
	defer srv.Close()

	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	host := &LitterboxHost{
		Source:    &mockSource{imgURL: "http://jf/img", imgBytes: []byte("fakeimg")},
		CachePath: filepath.Join(t.TempDir(), "urls.json"),
		Endpoint:  srv.URL,
		Now:       func() time.Time { return now },
	}
	sess := &Session{ItemID: "item-1", NowPlayingItem: NowPlayingItem{ID: "item-1", MediaType: MediaTypeMovie}}

	u1, err := host.Resolve(sess)
	if err != nil || !strings.HasPrefix(u1, "https://litter.catbox.moe/") || uploads != 1 {
		t.Fatalf("first resolve: url=%q uploads=%d err=%v", u1, uploads, err)
	}
	// Cached hit
	if _, err := host.Resolve(sess); err != nil || uploads != 1 {
		t.Fatalf("expected cache hit, uploads=%d err=%v", uploads, err)
	}
	// Advance 73 hours -> expired -> re-upload
	now = now.Add(73 * time.Hour)
	if _, err := host.Resolve(sess); err != nil || uploads != 2 {
		t.Fatalf("expected re-upload after 72h, uploads=%d err=%v", uploads, err)
	}
}

func TestLitterboxAutoPrune(t *testing.T) {
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	cachePath := filepath.Join(t.TempDir(), "urls.json")
	oldTS := now.Add(-80 * time.Hour).Unix()
	freshTS := now.Add(-1 * time.Hour).Unix()
	seed := []litterboxCacheEntry{
		{ID: "stale-1", URL: "https://litter.catbox.moe/old.jpg", Timestamp: json.Number(strings.TrimSpace(time.Unix(oldTS, 0).Format(""))).String()},
		{ID: "fresh-1", URL: "https://litter.catbox.moe/fresh.jpg", Timestamp: "9999999999"},
	}
	seed[0].Timestamp = "1000000"
	seed[1].Timestamp = "1795868400" // 1h before now
	_ = freshTS
	if err := writeJSONCache(cachePath, seed); err != nil {
		t.Fatalf("seed cache: %v", err)
	}

	host := &LitterboxHost{
		Source:    &mockSource{},
		CachePath: cachePath,
		Now:       func() time.Time { return now },
	}
	got, err := host.Resolve(&Session{ItemID: "fresh-1", NowPlayingItem: NowPlayingItem{ID: "fresh-1", MediaType: MediaTypeMovie}})
	if err != nil || got != "https://litter.catbox.moe/fresh.jpg" {
		t.Fatalf("expected fresh hit, got (%q, %v)", got, err)
	}
	entries, err := readJSONCache[litterboxCacheEntry](cachePath)
	if err != nil || len(entries) != 1 || entries[0].ID != "fresh-1" {
		t.Fatalf("expected stale entry pruned, got %+v (err=%v)", entries, err)
	}
}

func TestCatboxHost(t *testing.T) {
	uploads := 0
	var gotHash string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uploads++
		gotHash = r.FormValue("userhash")
		_, _ = w.Write([]byte("https://files.catbox.moe/perm99.png"))
	}))
	defer srv.Close()

	host := &CatboxHost{
		Source:    &mockSource{imgURL: "http://jf/img", imgBytes: []byte("fake")},
		UserHash:  "my-hash",
		CachePath: filepath.Join(t.TempDir(), "urls.json"),
		Endpoint:  srv.URL,
	}
	sess := &Session{ItemID: "item-c1", NowPlayingItem: NowPlayingItem{ID: "item-c1", MediaType: MediaTypeMovie}}
	u1, err := host.Resolve(sess)
	if err != nil || u1 != "https://files.catbox.moe/perm99.png" || uploads != 1 || gotHash != "my-hash" {
		t.Fatalf("first resolve: url=%q uploads=%d hash=%q err=%v", u1, uploads, gotHash, err)
	}
	if u2, err := host.Resolve(sess); err != nil || u2 != u1 || uploads != 1 {
		t.Fatalf("expected cached catbox hit, url=%q uploads=%d err=%v", u2, uploads, err)
	}
}

func TestPauseTimeout(t *testing.T) {
	pos := int64(100_000_000)
	run := int64(1_000_000_000)
	ps := &PlayState{IsPaused: true, PositionTicks: &pos}
	src := &mockSource{
		sessions: []RawSession{{
			UserName:       "alice",
			NowPlayingItem: &NowPlayingItem{Name: "Inception", MediaType: MediaTypeMovie, ID: "m1", RunTimeTicks: &run},
			PlayState:      ps,
		}},
	}
	pres := &mockPresence{}
	client, err := NewClientBuilder().
		Username("alice").
		ShowPaused(true).
		PauseTimeout(5 * time.Minute).
		WithSource(src).
		WithPresence(pres).
		Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	client.now = func() time.Time { return now }

	if s, err := client.SetActivity(); err != nil || s == "" {
		t.Fatalf("expected paused activity before timeout, got (%q, %v)", s, err)
	}
	if pres.lastActivity == nil || pres.lastActivity.Timestamps == nil || pres.lastActivity.Timestamps.Start == nil || *pres.lastActivity.Timestamps.Start != now.Unix() || pres.lastActivity.Timestamps.End != nil {
		t.Fatalf("expected paused elapsed start timestamp=%d with nil end, got %+v", now.Unix(), pres.lastActivity.Timestamps)
	}
	now = now.Add(6 * time.Minute)
	if s, err := client.SetActivity(); err != nil || s != "" {
		t.Fatalf("expected empty activity after timeout, got (%q, %v)", s, err)
	}
	// Resume resets timer
	ps.IsPaused = false
	if s, err := client.SetActivity(); err != nil || s == "" {
		t.Fatalf("expected resumed activity, got (%q, %v)", s, err)
	}
}

func TestDeviceFilterAndGlobalStatusType(t *testing.T) {
	pos := int64(50_000)
	src := &mockSource{
		sessions: []RawSession{
			{
				UserName:       "alice",
				DeviceName:     "Living Room TV",
				Client:         "Android TV",
				NowPlayingItem: &NowPlayingItem{Name: "Ignored", MediaType: MediaTypeBook, ID: "b1"},
				PlayState:      &PlayState{PositionTicks: &pos},
			},
			{
				UserName:       "alice",
				DeviceName:     "Workstation",
				Client:         "Jellyfin Media Player",
				NowPlayingItem: &NowPlayingItem{Name: "Dune Book", MediaType: MediaTypeBook, ID: "b2"},
				PlayState:      &PlayState{PositionTicks: &pos},
			},
		},
	}
	pres := &mockPresence{}
	client, err := NewClientBuilder().
		Username("alice").
		BlacklistDevices([]string{"living room tv"}).
		WhitelistDevices([]string{"jellyfin media player"}).
		DefaultStatusType(StatusTypeDetails).
		WithSource(src).
		WithPresence(pres).
		Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	summary, err := client.SetActivity()
	if err != nil || !strings.HasPrefix(summary, "Dune Book |") {
		t.Fatalf("unexpected summary: %q (err=%v)", summary, err)
	}
	if pres.lastActivity == nil || *pres.lastActivity.StatusDisplayType != discordipc.StatusDisplayDetails {
		t.Fatalf("expected global StatusDisplayDetails on Book, got %+v", pres.lastActivity)
	}
}

func TestUpdateVersionHoverText(t *testing.T) {
	pos := int64(100_000_000)
	run := int64(1_000_000_000)
	src := &mockSource{
		sessions: []RawSession{{
			UserName:       "alice",
			NowPlayingItem: &NowPlayingItem{Name: "Inception", MediaType: MediaTypeMovie, ID: "m1", RunTimeTicks: &run},
			PlayState:      &PlayState{PositionTicks: &pos},
		}},
	}
	pres := &mockPresence{}
	client, err := NewClientBuilder().
		Username("alice").
		UpdateVersion("9.9.9").
		WithSource(src).
		WithPresence(pres).
		Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if _, err := client.SetActivity(); err != nil {
		t.Fatalf("SetActivity: %v", err)
	}
	wantDefault := "Jellyfin-RPC v" + Version + " — Update v9.9.9 available"
	if pres.lastActivity.Assets.LargeText != wantDefault {
		t.Fatalf("got large_text=%q, want %q", pres.lastActivity.Assets.LargeText, wantDefault)
	}

	// Custom image_text appends update notice in parentheses
	customImg := "Studio A"
	client2, err := NewClientBuilder().
		Username("alice").
		MoviesDisplay(DisplayFormat{ImageText: &customImg}).
		WithSource(src).
		WithPresence(pres).
		Build()
	if err != nil {
		t.Fatalf("Build2: %v", err)
	}
	client2.SetUpdateVersion("9.9.9")
	if _, err := client2.SetActivity(); err != nil {
		t.Fatalf("SetActivity2: %v", err)
	}
	if pres.lastActivity.Assets.LargeText != "Studio A (Update v9.9.9 available)" {
		t.Fatalf("got custom large_text=%q", pres.lastActivity.Assets.LargeText)
	}
}
