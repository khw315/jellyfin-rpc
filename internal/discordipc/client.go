package discordipc

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"sync/atomic"
)

const (
	opHandshake uint32 = 0
	opFrame     uint32 = 1
	opClose     uint32 = 2
)

// ActivityType represents Discord's Rich Presence activity type.
type ActivityType int

const (
	ActivityTypePlaying   ActivityType = 0
	ActivityTypeListening ActivityType = 2
	ActivityTypeWatching  ActivityType = 3
)

// StatusDisplayType controls which field Discord shows in the user's status line.
type StatusDisplayType int

const (
	StatusDisplayName    StatusDisplayType = 0
	StatusDisplayState   StatusDisplayType = 1
	StatusDisplayDetails StatusDisplayType = 2
)

// Timestamps represents activity start/end Unix timestamps (seconds).
type Timestamps struct {
	Start *int64 `json:"start,omitempty"`
	End   *int64 `json:"end,omitempty"`
}

// Assets represents Rich Presence images and hover texts.
type Assets struct {
	LargeImage string `json:"large_image,omitempty"`
	LargeText  string `json:"large_text,omitempty"`
	SmallImage string `json:"small_image,omitempty"`
	SmallText  string `json:"small_text,omitempty"`
}

// Button represents a clickable Rich Presence button (max 2).
type Button struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

// Activity is the Discord SET_ACTIVITY payload.
type Activity struct {
	Type              *ActivityType      `json:"type,omitempty"`
	StatusDisplayType *StatusDisplayType `json:"status_display_type,omitempty"`
	Details           string             `json:"details,omitempty"`
	State             string             `json:"state,omitempty"`
	Timestamps        *Timestamps        `json:"timestamps,omitempty"`
	Assets            *Assets            `json:"assets,omitempty"`
	Buttons           []Button           `json:"buttons,omitempty"`
}

type handshakePayload struct {
	V        int    `json:"v"`
	ClientID string `json:"client_id"`
}

type setActivityCommand struct {
	Cmd   string          `json:"cmd"`
	Args  setActivityArgs `json:"args"`
	Nonce string          `json:"nonce"`
}

type setActivityArgs struct {
	PID      int       `json:"pid"`
	Activity *Activity `json:"activity"`
}

type ipcErrorResponse struct {
	Evt  string `json:"evt"`
	Data struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"data"`
}

// Client implements Discord's local IPC Rich Presence protocol.
type Client struct {
	clientID string
	dial     func() (io.ReadWriteCloser, error)

	mu    sync.Mutex
	conn  io.ReadWriteCloser
	nonce atomic.Uint64
}

// NewClient constructs a Discord IPC client for the given Discord Application ID.
func NewClient(clientID string) *Client {
	return &Client{
		clientID: clientID,
		dial:     openSocket,
	}
}

// Connect opens the local Discord IPC socket and completes the handshake.
func (c *Client) Connect() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.connectLocked()
}

// Reconnect closes any existing connection and re-establishes the IPC session.
func (c *Client) Reconnect() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	_ = c.closeLocked()
	return c.connectLocked()
}

// Close cleanly terminates the Discord IPC session.
func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closeLocked()
}

// SetActivity updates the user's Discord Rich Presence.
func (c *Client) SetActivity(act Activity) error {
	return c.sendActivity(&act)
}

// ClearActivity removes any currently displayed Discord Rich Presence.
func (c *Client) ClearActivity() error {
	return c.sendActivity(nil)
}

func (c *Client) connectLocked() error {
	conn, err := c.dial()
	if err != nil {
		return fmt.Errorf("discord ipc dial: %w", err)
	}
	c.conn = conn

	if err := c.sendLocked(opHandshake, handshakePayload{V: 1, ClientID: c.clientID}); err != nil {
		_ = c.closeLocked()
		return fmt.Errorf("discord ipc handshake send: %w", err)
	}
	if _, _, err := readFrame(c.conn); err != nil {
		_ = c.closeLocked()
		return fmt.Errorf("discord ipc handshake read: %w", err)
	}
	return nil
}

func (c *Client) closeLocked() error {
	if c.conn == nil {
		return nil
	}
	_ = writeFrame(c.conn, opClose, []byte("{}"))
	err := c.conn.Close()
	c.conn = nil
	return err
}

func (c *Client) sendActivity(act *Activity) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.conn == nil {
		return errors.New("discord ipc not connected")
	}

	cmd := setActivityCommand{
		Cmd: "SET_ACTIVITY",
		Args: setActivityArgs{
			PID:      os.Getpid(),
			Activity: act,
		},
		Nonce: fmt.Sprintf("%d-%d", os.Getpid(), c.nonce.Add(1)),
	}
	if err := c.sendLocked(opFrame, cmd); err != nil {
		return err
	}

	_, resp, err := readFrame(c.conn)
	if err != nil {
		return err
	}
	var errResp ipcErrorResponse
	if json.Unmarshal(resp, &errResp) == nil && errResp.Evt == "ERROR" {
		return fmt.Errorf("discord ipc error (%d): %s", errResp.Data.Code, errResp.Data.Message)
	}
	return nil
}

func (c *Client) sendLocked(op uint32, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return writeFrame(c.conn, op, data)
}

func writeFrame(w io.Writer, op uint32, payload []byte) error {
	var buf bytes.Buffer
	buf.Grow(8 + len(payload))
	_ = binary.Write(&buf, binary.LittleEndian, op)
	_ = binary.Write(&buf, binary.LittleEndian, uint32(len(payload)))
	buf.Write(payload)
	_, err := w.Write(buf.Bytes())
	return err
}

const maxFrameSize = 1 << 20 // 1 MiB safety cap against corrupted IPC frames

func readFrame(r io.Reader) (uint32, []byte, error) {
	var header [8]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return 0, nil, err
	}
	op := binary.LittleEndian.Uint32(header[0:4])
	length := binary.LittleEndian.Uint32(header[4:8])
	if length > maxFrameSize {
		return 0, nil, fmt.Errorf("discord ipc frame too large: %d bytes (max %d)", length, maxFrameSize)
	}
	payload := make([]byte, length)
	if _, err := io.ReadFull(r, payload); err != nil {
		return 0, nil, err
	}
	return op, payload, nil
}
