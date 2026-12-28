package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

const (
	protocol    = "rex.control.v1"
	apiRevision = 64 // of the Rex server this was written against
	timeout     = 10 * time.Second
)

// client is a connection to the control API of the Rex server: JSON messages
// over a WebSocket, on a Unix socket. "rex api list" documents the methods.
type client struct {
	path    string
	conn    *websocket.Conn
	changed chan struct{} // the layout of a session may have changed
	done    chan struct{} // closed when the connection is lost, err is then set
	err     error

	mu      sync.Mutex
	last    int
	waiting map[string]chan message
}

// message is what the server sends: the response to a request, which has its ID,
// or an event.
type message struct {
	Type    string          `json:"type"`
	ID      string          `json:"id"`
	Payload json.RawMessage `json:"payload"`
	Error   *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func socketPath(server string) (string, error) {
	if server == "" {
		return "", errors.New("REX_SERVER is not set: run this from a Rex terminal")
	}
	path := server
	if raw, ok := strings.CutPrefix(server, "unix://"); ok {
		var err error
		path, err = url.PathUnescape(raw)
		if err != nil {
			return "", fmt.Errorf("invalid Rex socket URL: %w", err)
		}
	}
	if !strings.HasPrefix(path, "/") {
		return "", fmt.Errorf("REX_SERVER is %s, and only a Unix socket is supported", server)
	}
	return path, nil
}

func dial(server string) (*client, error) {
	path, err := socketPath(server)
	if err != nil {
		return nil, err
	}
	return dialSocket(path)
}

func dialSocket(path string) (*client, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, "ws://rex/api/control", &websocket.DialOptions{
		Subprotocols: []string{protocol},
		HTTPClient: &http.Client{Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return new(net.Dialer).DialContext(ctx, "unix", path)
			},
		}},
	})
	if err != nil {
		return nil, fmt.Errorf("connecting to Rex: %w", err)
	}
	conn.SetReadLimit(16 << 20)
	hello := map[string]any{
		"type":         "hello",
		"client":       map[string]string{"kind": "cli", "platform": "macos", "name": "rex-hud", "version": "1"},
		"api_revision": apiRevision,
	}
	var welcome message
	if err = wsjson.Write(ctx, conn, hello); err == nil {
		err = wsjson.Read(ctx, conn, &welcome)
	}
	if err == nil && welcome.Type != "welcome" {
		err = fmt.Errorf("unexpected answer %q", welcome.Type)
	}
	if err != nil {
		conn.CloseNow()
		return nil, fmt.Errorf("connecting to Rex: %w", err)
	}
	c := &client{path: path, conn: conn, changed: make(chan struct{}, 1), done: make(chan struct{}), waiting: map[string]chan message{}}
	go c.read()
	return c, nil
}

func (c *client) close() { c.conn.Close(websocket.StatusNormalClosure, "") }

func (c *client) read() {
	defer close(c.done)
	for {
		_, data, err := c.conn.Read(context.Background())
		if err != nil {
			c.err = fmt.Errorf("lost the connection to Rex: %w", err)
			return
		}
		var m message
		if json.Unmarshal(data, &m) != nil {
			continue
		}
		switch m.Type {
		case "response":
			c.mu.Lock()
			answer := c.waiting[m.ID]
			delete(c.waiting, m.ID)
			c.mu.Unlock()
			if answer != nil {
				answer <- m
			}
		case "event":
			if !layoutEvent(m.Payload) {
				continue
			}
			select {
			case c.changed <- struct{}{}:
			default: // one is already waiting
			}
		}
	}
}

// call runs a method of the API. result can be nil if it is of no interest.
func (c *client) call(method string, args, result any) error {
	answer := make(chan message, 1)
	c.mu.Lock()
	c.last++
	id := strconv.Itoa(c.last)
	c.waiting[id] = answer
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.waiting, id)
		c.mu.Unlock()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	request := map[string]any{"type": "request", "id": id, "method": method, "payload": args}
	if err := wsjson.Write(ctx, c.conn, request); err != nil {
		return fmt.Errorf("%s: %w", method, err)
	}
	select {
	case m := <-answer:
		if m.Error != nil {
			return fmt.Errorf("%s: %s (%s)", method, m.Error.Message, m.Error.Code)
		}
		if result == nil {
			return nil
		}
		return json.Unmarshal(m.Payload, result)
	case <-c.done:
		return c.err
	case <-ctx.Done():
		return fmt.Errorf("%s: no answer", method)
	}
}

// sessions returns the ID of all sessions, or of the one called only.
func (c *client) sessions(only string) ([]string, error) {
	var list struct {
		Sessions []struct {
			ID    string `json:"session_id"`
			Label string `json:"label"`
		} `json:"sessions"`
	}
	if err := c.call("session.list", struct{}{}, &list); err != nil {
		return nil, err
	}
	var ids []string
	for _, s := range list.Sessions {
		if only == "" || only == s.ID || only == s.Label {
			ids = append(ids, s.ID)
		}
	}
	if only != "" && len(ids) == 0 {
		return nil, fmt.Errorf("no session called %q", only)
	}
	return ids, nil
}
