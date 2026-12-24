package jellyfinrpc

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/khw315/jellyfin-rpc/internal/discordipc"
)

type countingPresence struct {
	setCount int
	last     *discordipc.Activity
}

func (p *countingPresence) Connect() error                         { return nil }
func (p *countingPresence) Reconnect() error                       { return nil }
func (p *countingPresence) Close() error                           { return nil }
func (p *countingPresence) ClearActivity() error                   { return nil }
func (p *countingPresence) SetActivity(a discordipc.Activity) error { p.setCount++; p.last = &a; return nil }

func TestWebSocketWatcherReceivesSessionsAndRepliesKeepAlive(t *testing.T) {
	gotStart := make(chan bool, 1)
	gotKeepAlive := make(chan bool, 1)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/socket" || r.URL.Query().Get("api_key") != "secret" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.CloseNow() }()

		ctx := r.Context()
		_, msg, err := conn.Read(ctx)
		if err == nil {
			var env wsEnvelope
			if json.Unmarshal(msg, &env) == nil && env.MessageType == "SessionsStart" {
				gotStart <- true
			}
		}

		// Send KeepAlive and expect a KeepAlive reply
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"MessageType":"ForceKeepAlive","Data":30}`))
		_, reply, err := conn.Read(ctx)
		if err == nil {
			var env wsEnvelope
			if json.Unmarshal(reply, &env) == nil && env.MessageType == "KeepAlive" {
				gotKeepAlive <- true
			}
		}

		// Push a Sessions broadcast
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"MessageType":"Sessions","Data":[{"UserName":"alice","NowPlayingItem":{"Name":"Dune","Type":"Movie","Id":"m1"},"PlayState":{"IsPaused":false}}]}`))
		<-ctx.Done()
	}))
	defer srv.Close()

	watcher, err := NewWebSocketWatcher(srv.URL, "secret", false)
	if err != nil {
		t.Fatalf("NewWebSocketWatcher: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	received := make(chan []RawSession, 1)
	go watcher.Run(ctx, func(s []RawSession) {
		select {
		case received <- s:
		default:
		}
		cancel()
	}, nil)

	select {
	case <-gotStart:
	case <-ctx.Done():
		t.Fatal("timed out waiting for SessionsStart")
	}
	select {
	case <-gotKeepAlive:
	case <-ctx.Done():
		t.Fatal("timed out waiting for KeepAlive reply")
	}
	select {
	case sessions := <-received:
		if len(sessions) != 1 || sessions[0].NowPlayingItem.Name != "Dune" {
			t.Fatalf("unexpected sessions: %+v", sessions)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Sessions callback")
	}
}

func TestSetActivityDeduplicationOnNormalPlaybackAndSeek(t *testing.T) {
	pos := int64(100 * 10_000_000)
	run := int64(1000 * 10_000_000)
	ps := &PlayState{IsPaused: false, PositionTicks: &pos}
	raw := []RawSession{{
		UserName:       "alice",
		NowPlayingItem: &NowPlayingItem{Name: "Inception", MediaType: MediaTypeMovie, ID: "m1", RunTimeTicks: &run},
		PlayState:      ps,
	}}

	pres := &countingPresence{}
	client, err := NewClientBuilder().
		Username("alice").
		WithSource(&mockSource{}).
		WithPresence(pres).
		Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	now := time.Date(2026, 11, 28, 22, 0, 0, 0, time.UTC)
	client.now = func() time.Time { return now }

	// 1. Initial push -> sends to Discord
	if _, sent, err := client.SetActivityFromSessions(raw); err != nil || !sent || pres.setCount != 1 {
		t.Fatalf("initial push: sent=%v count=%d err=%v", sent, pres.setCount, err)
	}

	// 2. Normal playback advances 2s -> startUnix unchanged -> skipped!
	now = now.Add(2 * time.Second)
	pos += 2 * 10_000_000
	if _, sent, err := client.SetActivityFromSessions(raw); err != nil || sent || pres.setCount != 1 {
		t.Fatalf("normal playback should be deduped: sent=%v count=%d err=%v", sent, pres.setCount, err)
	}

	// 3. User seeks +30s -> sends updated timestamp to Discord!
	pos += 30 * 10_000_000
	if _, sent, err := client.SetActivityFromSessions(raw); err != nil || !sent || pres.setCount != 2 {
		t.Fatalf("seek should trigger send: sent=%v count=%d err=%v", sent, pres.setCount, err)
	}

	// 4. User pauses -> sends paused state to Discord!
	ps.IsPaused = true
	if _, sent, err := client.SetActivityFromSessions(raw); err != nil || !sent || pres.setCount != 3 {
		t.Fatalf("pause should trigger send: sent=%v count=%d err=%v", sent, pres.setCount, err)
	}
}
