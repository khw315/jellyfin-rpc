package discordipc

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
)

type fakeIPCConn struct {
	written bytes.Buffer
	replies bytes.Buffer
	closed  bool
}

func (f *fakeIPCConn) Read(p []byte) (int, error)  { return f.replies.Read(p) }
func (f *fakeIPCConn) Write(p []byte) (int, error) { return f.written.Write(p) }
func (f *fakeIPCConn) Close() error                { f.closed = true; return nil }

func TestFrameRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	payload := []byte(`{"hello":"world"}`)
	if err := writeFrame(&buf, opFrame, payload); err != nil {
		t.Fatalf("writeFrame: %v", err)
	}
	op, got, err := readFrame(&buf)
	if err != nil {
		t.Fatalf("readFrame: %v", err)
	}
	if op != opFrame || string(got) != string(payload) {
		t.Fatalf("got op=%d payload=%q, want op=%d payload=%q", op, got, opFrame, payload)
	}
}

func TestClientHandshakeSetAndClear(t *testing.T) {
	conn := &fakeIPCConn{}
	_ = writeFrame(&conn.replies, opFrame, []byte(`{"evt":"READY"}`))
	_ = writeFrame(&conn.replies, opFrame, []byte(`{"cmd":"SET_ACTIVITY","data":{}}`))
	_ = writeFrame(&conn.replies, opFrame, []byte(`{"cmd":"SET_ACTIVITY","data":{}}`))

	c := &Client{
		clientID: "1053747938519679018",
		dial:     func() (io.ReadWriteCloser, error) { return conn, nil },
	}
	if err := c.Connect(); err != nil {
		t.Fatalf("Connect: %v", err)
	}

	actType := ActivityTypeWatching
	statusType := StatusDisplayDetails
	start := int64(1000)
	end := int64(2000)
	err := c.SetActivity(Activity{
		Type:              &actType,
		StatusDisplayType: &statusType,
		Details:           "Inception",
		State:             "Sci-Fi",
		Timestamps:        &Timestamps{Start: &start, End: &end},
		Assets:            &Assets{LargeImage: "https://example.com/a.png", LargeText: "Jellyfin-RPC"},
		Buttons:           []Button{{Label: "IMDB", URL: "https://imdb.com"}},
	})
	if err != nil {
		t.Fatalf("SetActivity: %v", err)
	}

	if err := c.ClearActivity(); err != nil {
		t.Fatalf("ClearActivity: %v", err)
	}
	if err := c.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if !conn.closed {
		t.Fatal("expected connection to be closed")
	}

	// Verify frames written: handshake, set_activity, clear_activity, close
	op0, p0, err := readFrame(&conn.written)
	if err != nil || op0 != opHandshake {
		t.Fatalf("frame 0: op=%d err=%v", op0, err)
	}
	var hs handshakePayload
	if err := json.Unmarshal(p0, &hs); err != nil || hs.ClientID != "1053747938519679018" {
		t.Fatalf("unexpected handshake: %s", p0)
	}

	op1, p1, err := readFrame(&conn.written)
	if err != nil || op1 != opFrame {
		t.Fatalf("frame 1: op=%d err=%v", op1, err)
	}
	var cmd setActivityCommand
	if err := json.Unmarshal(p1, &cmd); err != nil {
		t.Fatalf("unmarshal set_activity: %v", err)
	}
	if cmd.Args.Activity == nil || *cmd.Args.Activity.Type != ActivityTypeWatching || *cmd.Args.Activity.StatusDisplayType != StatusDisplayDetails {
		t.Fatalf("unexpected activity payload: %s", p1)
	}

	op2, p2, err := readFrame(&conn.written)
	if err != nil || op2 != opFrame {
		t.Fatalf("frame 2: op=%d err=%v", op2, err)
	}
	var clearCmd setActivityCommand
	if err := json.Unmarshal(p2, &clearCmd); err != nil || clearCmd.Args.Activity != nil {
		t.Fatalf("expected nil activity on clear, got: %s", p2)
	}
}

type failingWriteConn struct{ fakeIPCConn }

func (f *failingWriteConn) Write(_ []byte) (int, error) { return 0, errors.New("write failed") }

func TestClientErrorsAndReconnect(t *testing.T) {
	c := NewClient("12345")
	if c.clientID != "12345" {
		t.Fatalf("clientID = %q", c.clientID)
	}
	if err := c.Close(); err != nil {
		t.Fatalf("Close on nil conn: %v", err)
	}
	if err := c.SetActivity(Activity{Details: "x"}); err == nil {
		t.Fatal("expected error when not connected")
	}

	// Dial failure
	c.dial = func() (io.ReadWriteCloser, error) { return nil, errors.New("no socket") }
	if err := c.Connect(); err == nil {
		t.Fatal("expected dial error")
	}

	// Handshake write failure
	c.dial = func() (io.ReadWriteCloser, error) { return &failingWriteConn{}, nil }
	if err := c.Connect(); err == nil {
		t.Fatal("expected handshake write error")
	}

	// Handshake read failure (empty replies)
	c.dial = func() (io.ReadWriteCloser, error) { return &fakeIPCConn{}, nil }
	if err := c.Connect(); err == nil {
		t.Fatal("expected handshake read error")
	}

	// Reconnect + Discord ERROR response
	conn := &fakeIPCConn{}
	_ = writeFrame(&conn.replies, opFrame, []byte(`{"evt":"READY"}`))
	_ = writeFrame(&conn.replies, opFrame, []byte(`{"evt":"ERROR","data":{"code":4000,"message":"invalid"}}`))
	c.dial = func() (io.ReadWriteCloser, error) { return conn, nil }
	if err := c.Reconnect(); err != nil {
		t.Fatalf("Reconnect: %v", err)
	}
	if err := c.SetActivity(Activity{Details: "bad"}); err == nil || !strings.Contains(err.Error(), "invalid") {
		t.Fatalf("expected discord ipc error, got %v", err)
	}

	// Truncated readFrame
	if _, _, err := readFrame(bytes.NewReader([]byte{1, 2})); err == nil {
		t.Fatal("expected header EOF")
	}
	if _, _, err := readFrame(bytes.NewReader([]byte{1, 0, 0, 0, 10, 0, 0, 0, 'a'})); err == nil {
		t.Fatal("expected payload EOF")
	}
	// Oversized frame header (> maxFrameSize) must fail without allocating
	if _, _, err := readFrame(bytes.NewReader([]byte{1, 0, 0, 0, 0xff, 0xff, 0xff, 0xff})); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("expected frame too large error, got %v", err)
	}
}
