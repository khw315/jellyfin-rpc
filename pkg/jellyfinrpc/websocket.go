package jellyfinrpc

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coder/websocket"
)

type wsEnvelope struct {
	MessageType string          `json:"MessageType"`
	Data        json.RawMessage `json:"Data,omitempty"`
}

// WebSocketWatcher subscribes to Jellyfin's /socket endpoint for real-time Sessions updates.
type WebSocketWatcher struct {
	wsURL      string
	apiKey     string
	headers    http.Header
	httpClient *http.Client
}

// NewWebSocketWatcher builds a watcher targeting ws(s)://<jellyfin>/socket.
func NewWebSocketWatcher(rawURL, apiKey string, selfSigned bool) (*WebSocketWatcher, error) {
	if !strings.HasSuffix(rawURL, "/") {
		rawURL += "/"
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, fmt.Errorf("invalid jellyfin url %q", rawURL)
	}
	switch parsed.Scheme {
	case "https":
		parsed.Scheme = "wss"
	case "http":
		parsed.Scheme = "ws"
	case "ws", "wss":
	default:
		return nil, fmt.Errorf("unsupported url scheme %q", parsed.Scheme)
	}

	wsEndpoint := parsed.ResolveReference(&url.URL{Path: "socket"})
	q := wsEndpoint.Query()
	q.Set("api_key", apiKey)
	q.Set("deviceId", "jellyfin-rpc")
	wsEndpoint.RawQuery = q.Encode()

	transport := http.DefaultTransport.(*http.Transport).Clone()
	if selfSigned {
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // explicitly requested by user config
	}
	headers := http.Header{}
	headers.Set("Authorization", fmt.Sprintf(`MediaBrowser Token="%s"`, apiKey))
	headers.Set("X-Emby-Token", apiKey)

	return &WebSocketWatcher{
		wsURL:      wsEndpoint.String(),
		apiKey:     apiKey,
		headers:    headers,
		httpClient: &http.Client{Transport: transport},
	}, nil
}

func (w *WebSocketWatcher) redactErr(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if w.apiKey != "" {
		msg = strings.ReplaceAll(msg, w.apiKey, "[REDACTED]")
		if escaped := url.QueryEscape(w.apiKey); escaped != w.apiKey {
			msg = strings.ReplaceAll(msg, escaped, "[REDACTED]")
		}
	}
	return msg
}

func (w *WebSocketWatcher) dialOptions() *websocket.DialOptions {
	return &websocket.DialOptions{
		HTTPClient: w.httpClient,
		HTTPHeader: w.headers,
	}
}

// Probe verifies that the Jellyfin WebSocket endpoint accepts a connection.
func (w *WebSocketWatcher) Probe(ctx context.Context) error {
	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(probeCtx, w.wsURL, w.dialOptions())
	if err != nil {
		return fmt.Errorf("%s", w.redactErr(err))
	}
	_ = conn.CloseNow()
	return nil
}

// Run maintains a persistent WebSocket connection and invokes onSessions for each
// real-time Sessions broadcast. Automatically reconnects with exponential backoff.
func (w *WebSocketWatcher) Run(ctx context.Context, onSessions func([]RawSession), onState func(connected bool)) {
	delay := 2 * time.Second
	const maxDelay = 60 * time.Second
	disconnectedLogged := false

	for {
		if ctx.Err() != nil {
			return
		}
		err := w.runOnce(ctx, onSessions, func(connected bool) {
			if connected {
				delay = 2 * time.Second
				disconnectedLogged = false
			}
			if onState != nil {
				onState(connected)
			}
		})
		if ctx.Err() != nil {
			return
		}
		redacted := w.redactErr(err)
		if !disconnectedLogged {
			slog.Warn("Jellyfin WebSocket disconnected; falling back to HTTP polling while reconnecting", "err", redacted, "retry_in", delay)
			disconnectedLogged = true
		} else {
			slog.Debug("Jellyfin WebSocket reconnect attempt failed", "err", redacted, "retry_in", delay)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		delay = min(delay*2, maxDelay)
	}
}

func (w *WebSocketWatcher) runOnce(ctx context.Context, onSessions func([]RawSession), onState func(connected bool)) error {
	dialCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	conn, _, err := websocket.Dial(dialCtx, w.wsURL, w.dialOptions())
	cancel()
	if err != nil {
		return err
	}
	defer func() {
		onState(false)
		_ = conn.Close(websocket.StatusNormalClosure, "")
	}()
	// Jellyfin /Sessions payloads can exceed the default 32KB read limit on busy servers.
	conn.SetReadLimit(4 << 20)

	startMsg := []byte(`{"MessageType":"SessionsStart","Data":"0,1500"}`)
	if err := conn.Write(ctx, websocket.MessageText, startMsg); err != nil {
		return fmt.Errorf("send SessionsStart: %w", err)
	}
	onState(true)
	slog.Info("Connected to Jellyfin WebSocket for real-time updates")

	for {
		_, payload, err := conn.Read(ctx)
		if err != nil {
			return err
		}
		var env wsEnvelope
		if err := json.Unmarshal(payload, &env); err != nil {
			continue
		}
		switch env.MessageType {
		case "ForceKeepAlive", "KeepAlive":
			_ = conn.Write(ctx, websocket.MessageText, []byte(`{"MessageType":"KeepAlive"}`))
		case "Sessions":
			var sessions []RawSession
			if err := json.Unmarshal(env.Data, &sessions); err == nil && onSessions != nil {
				onSessions(sessions)
			}
		}
	}
}
