package main

import (
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

// fakeRex answers as the Rex server does, and hangs up when asked to.
func fakeRex(t *testing.T) string {
	dir, err := os.MkdirTemp("/tmp", "rex-hud") // the path of a socket must be short
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "s")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{protocol}})
		if err != nil {
			return
		}
		defer conn.CloseNow()
		type object = map[string]any
		for {
			var in object
			if wsjson.Read(r.Context(), conn, &in) != nil {
				return
			}
			var out object
			switch in["method"] {
			case nil:
				out = object{"type": "welcome", "protocol": protocol}
			case "session.list":
				wsjson.Write(r.Context(), conn, object{"type": "event", "seq": 1, "payload": object{
					"type": "session_event", "payload": object{"event": object{"type": "session_view_changed"}}}})
				out = object{"type": "response", "id": in["id"], "payload": object{"sessions": []object{
					{"session_id": "session:1", "label": "one"}, {"session_id": "session:2", "label": "two"}}}}
			case "hang.up":
				return
			default:
				out = object{"type": "response", "id": in["id"], "error": object{
					"code": "method_not_found", "message": "no such method", "status": 404}}
			}
			wsjson.Write(r.Context(), conn, out)
		}
	})}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
	return "unix://" + path
}

func TestClient(t *testing.T) {
	c, err := dial(fakeRex(t))
	if err != nil {
		t.Fatal(err)
	}
	defer c.close()
	if ids, err := c.sessions("two"); err != nil || len(ids) != 1 || ids[0] != "session:2" {
		t.Errorf("got %v %v", ids, err)
	}
	if _, err := c.sessions("three"); err == nil {
		t.Error("an unknown session must be an error")
	}
	select {
	case <-c.changed:
	case <-time.After(time.Second):
		t.Error("the event was missed")
	}
	if err := c.call("no.such", nil, nil); err == nil || !strings.Contains(err.Error(), "method_not_found") {
		t.Errorf("got %v", err)
	}
	if err := c.call("hang.up", nil, nil); err == nil || !strings.Contains(err.Error(), "lost the connection") {
		t.Errorf("got %v", err)
	}
}

func TestDialRefusesWhatItCanNotReach(t *testing.T) {
	for _, server := range []string{"", "https://example.com", "unix:///nowhere/s"} {
		if _, err := dial(server); err == nil {
			t.Errorf("%q must be an error", server)
		}
	}
}
