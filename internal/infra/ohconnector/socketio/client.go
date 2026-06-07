// Package socketio provides a minimal Socket.IO v4 (Engine.IO v4) client over WebSocket.
//
// It implements the standard polling-handshake → WebSocket-upgrade flow that
// socket.io servers expect, and exposes a simple event-based API for emitting
// and receiving Socket.IO events.
package socketio

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// EventHandler is invoked when a Socket.IO event with a registered name is received.
// data contains the raw JSON of the first event argument (may be nil).
type EventHandler func(data json.RawMessage)

// DialOptions configures the Socket.IO connection.
type DialOptions struct {
	// ExtraHeaders are set on both the initial polling HTTP request and the
	// subsequent WebSocket upgrade handshake.  openHAB Cloud uses these to
	// authenticate the client (uuid, secret, openhabversion, …).
	ExtraHeaders map[string]string
}

// Client is a Socket.IO v4 client that communicates over a single WebSocket connection.
// It is safe to call Emit from multiple goroutines concurrently.
type Client struct {
	conn     *websocket.Conn
	mu       sync.Mutex      // serialises writes
	handlers map[string]EventHandler
	closed   chan struct{}
	once     sync.Once
}

// NewClient allocates a Client ready for handler registration.
// Call On to register event handlers, then Dial to connect.
func NewClient() *Client {
	return &Client{
		handlers: make(map[string]EventHandler),
		closed:   make(chan struct{}),
	}
}

// On registers a handler for the given Socket.IO event name.
// Must be called before Dial.
func (c *Client) On(event string, handler EventHandler) {
	c.handlers[event] = handler
}

// Dial performs the Engine.IO polling handshake and WebSocket upgrade, then starts the
// read loop.  Call after all On registrations are complete.
func (c *Client) Dial(serverURL string, opts DialOptions) error {
	// Step 1 – polling handshake to obtain session ID
	hs, err := pollingHandshake(serverURL, opts.ExtraHeaders)
	if err != nil {
		return fmt.Errorf("Engine.IO polling handshake: %w", err)
	}
	slog.Debug("Engine.IO handshake complete",
		"sid", hs.SID,
		"pingInterval", hs.PingInterval,
		"pingTimeout", hs.PingTimeout,
	)

	// Step 2 – WebSocket upgrade
	wsURL := buildWSURL(serverURL, hs.SID)
	header := http.Header{}
	for k, v := range opts.ExtraHeaders {
		header.Set(k, v)
	}

	dialer := websocket.Dialer{HandshakeTimeout: 20 * time.Second}
	conn, _, err := dialer.Dial(wsURL, header)
	if err != nil {
		return fmt.Errorf("WebSocket upgrade: %w", err)
	}
	c.conn = conn

	// Step 3 – Engine.IO probe exchange
	if err := conn.WriteMessage(websocket.TextMessage, []byte("2probe")); err != nil {
		conn.Close()
		return fmt.Errorf("send EIO probe: %w", err)
	}
	_, msg, err := conn.ReadMessage()
	if err != nil {
		conn.Close()
		return fmt.Errorf("read EIO probe response: %w", err)
	}
	if string(msg) != "3probe" {
		conn.Close()
		return fmt.Errorf("unexpected EIO probe response: %q", string(msg))
	}

	// Step 4 – confirm WebSocket transport upgrade
	if err := conn.WriteMessage(websocket.TextMessage, []byte("5")); err != nil {
		conn.Close()
		return fmt.Errorf("send EIO upgrade packet: %w", err)
	}

	// Step 5 – Socket.IO namespace CONNECT for the default namespace "/"
	if err := conn.WriteMessage(websocket.TextMessage, []byte("40")); err != nil {
		conn.Close()
		return fmt.Errorf("send SIO namespace connect: %w", err)
	}
	// Read and verify the namespace connect acknowledgement
	_, msg, err = conn.ReadMessage()
	if err != nil {
		conn.Close()
		return fmt.Errorf("read SIO connect ack: %w", err)
	}
	if !strings.HasPrefix(string(msg), "40") {
		conn.Close()
		return fmt.Errorf("unexpected SIO connect ack: %q", string(msg))
	}

	slog.Info("Socket.IO connection established to openHAB Cloud")

	go c.readLoop(time.Duration(hs.PingInterval) * time.Millisecond)
	return nil
}

// Emit sends a Socket.IO event with name and data to the server.
// data must be JSON-marshallable.  Safe to call from multiple goroutines.
func (c *Client) Emit(event string, data interface{}) error {
	payload, err := json.Marshal([]interface{}{event, data})
	if err != nil {
		return fmt.Errorf("marshal emit payload: %w", err)
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	return c.conn.WriteMessage(websocket.TextMessage, append([]byte("42"), payload...))
}

// Closed returns a channel that is closed once the connection terminates.
func (c *Client) Closed() <-chan struct{} {
	return c.closed
}

func (c *Client) closeOnce() {
	c.once.Do(func() {
		c.conn.Close()
		close(c.closed)
	})
}

// readLoop is the main receive loop.  It handles Engine.IO ping/pong and
// dispatches Socket.IO events to registered handlers.
func (c *Client) readLoop(_ time.Duration) {
	defer c.closeOnce()

	for {
		_, msg, err := c.conn.ReadMessage()
		if err != nil {
			if !isNormalClose(err) {
				slog.Warn("Socket.IO read error", "err", err)
			}
			return
		}

		s := string(msg)
		if len(s) == 0 {
			continue
		}

		switch s[0] {
		case '1': // Engine.IO CLOSE
			slog.Info("Server sent Engine.IO CLOSE")
			return

		case '2': // Engine.IO PING – reply with PONG
			c.mu.Lock()
			_ = c.conn.WriteMessage(websocket.TextMessage, []byte("3"))
			c.mu.Unlock()
			slog.Debug("Engine.IO ping → pong")

		case '4': // Engine.IO MESSAGE → Socket.IO packet
			if len(s) >= 2 {
				c.handleSIOPacket(s[1:])
			}

		default:
			slog.Debug("Ignoring unknown Engine.IO packet", "raw", s)
		}
	}
}

func (c *Client) handleSIOPacket(data string) {
	if len(data) == 0 {
		return
	}
	switch data[0] {
	case '0': // SIO CONNECT confirmation (already processed in Dial)
		slog.Debug("Socket.IO namespace connected", "data", data[1:])
	case '1': // SIO DISCONNECT
		slog.Info("Socket.IO namespace disconnected by server")
		c.closeOnce()
	case '2': // SIO EVENT
		c.dispatchEvent(data[1:])
	case '4': // SIO ERROR
		slog.Warn("Socket.IO error from server", "data", data[1:])
	default:
		slog.Debug("Ignoring Socket.IO packet", "type", string(data[0]))
	}
}

func (c *Client) dispatchEvent(raw string) {
	// raw is a JSON array: ["eventName", <payload>, ...]
	var parts []json.RawMessage
	if err := json.Unmarshal([]byte(raw), &parts); err != nil {
		slog.Warn("Failed to parse Socket.IO event array", "raw", raw, "err", err)
		return
	}
	if len(parts) < 1 {
		return
	}

	var eventName string
	if err := json.Unmarshal(parts[0], &eventName); err != nil {
		slog.Warn("Failed to parse Socket.IO event name", "err", err)
		return
	}

	handler, ok := c.handlers[eventName]
	if !ok {
		slog.Debug("No handler registered for Socket.IO event", "event", eventName)
		return
	}

	var payload json.RawMessage
	if len(parts) > 1 {
		payload = parts[1]
	}
	handler(payload)
}

// --- Engine.IO helpers ---

type handshake struct {
	SID          string   `json:"sid"`
	Upgrades     []string `json:"upgrades"`
	PingInterval int      `json:"pingInterval"` // milliseconds
	PingTimeout  int      `json:"pingTimeout"`  // milliseconds
}

func pollingHandshake(serverURL string, extraHeaders map[string]string) (*handshake, error) {
	pollURL := strings.TrimRight(serverURL, "/") + "/socket.io/?EIO=4&transport=polling"

	req, err := http.NewRequest(http.MethodGet, pollURL, nil)
	if err != nil {
		return nil, err
	}
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}

	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("polling request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("polling returned HTTP %d: %s", resp.StatusCode, body)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read polling response: %w", err)
	}

	// EIO=4 response: one or more packets separated by ASCII 0x1e.
	// Each packet is "<type><data>".  We only need the first (OPEN) packet.
	bodyStr := string(body)
	if idx := strings.IndexByte(bodyStr, '\x1e'); idx != -1 {
		bodyStr = bodyStr[:idx]
	}
	if !strings.HasPrefix(bodyStr, "0") {
		return nil, fmt.Errorf("unexpected EIO polling response: %q", bodyStr)
	}

	var hs handshake
	if err := json.Unmarshal([]byte(bodyStr[1:]), &hs); err != nil {
		return nil, fmt.Errorf("unmarshal EIO handshake: %w", err)
	}
	if hs.SID == "" {
		return nil, fmt.Errorf("EIO handshake missing sid")
	}
	return &hs, nil
}

func buildWSURL(serverURL, sid string) string {
	base := strings.TrimRight(serverURL, "/")
	// Convert scheme: https → wss, http → ws.  Replace https first to avoid
	// partial match against the "http" prefix inside "https".
	base = strings.Replace(base, "https://", "wss://", 1)
	base = strings.Replace(base, "http://", "ws://", 1)

	params := url.Values{}
	params.Set("EIO", "4")
	params.Set("transport", "websocket")
	params.Set("sid", sid)
	return base + "/socket.io/?" + params.Encode()
}

func isNormalClose(err error) bool {
	if err == nil || err == io.EOF {
		return true
	}
	s := err.Error()
	return strings.Contains(s, "use of closed network connection") ||
		strings.Contains(s, "websocket: close")
}
