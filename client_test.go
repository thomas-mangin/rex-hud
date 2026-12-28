package main

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func socketDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "rex-hud") // the path of a socket must be short
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

// fakeRexAt answers as the Rex server does, and hangs up when asked to.
func fakeRexAt(t *testing.T, path string) string {
	t.Helper()
	return serveRex(t, path, nil)
}

type object = map[string]any

func serveRex(t *testing.T, path string, respond func(object) object) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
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
		for {
			var in object
			if wsjson.Read(r.Context(), conn, &in) != nil {
				return
			}
			if respond != nil && in["method"] != nil {
				if payload := respond(in); payload != nil {
					wsjson.Write(r.Context(), conn, object{"type": "response", "id": in["id"], "payload": payload})
					continue
				}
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
			case "test.socket":
				out = object{"type": "response", "id": in["id"], "payload": path}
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

func TestEscapedSocket(t *testing.T) {
	server := fakeRexAt(t, filepath.Join(socketDir(t), "Application Support", "server.sock"))
	for _, addr := range []string{server, strings.ReplaceAll(server, " ", "%20")} {
		c, err := dial(addr)
		if err != nil {
			t.Fatal(err)
		}
		c.close()
	}
}

func TestWatchAfterLogin(t *testing.T) {
	home := socketDir(t)
	run := filepath.Join(home, "run")
	t.Setenv("HOME", home)
	t.Setenv("XDG_RUNTIME_DIR", run)
	app := filepath.Join(home, "Library", "Application Support", "rex", "server.sock")
	xdg := filepath.Join(run, "rex", "server.sock")
	for _, tc := range []struct{ name, saved, other string }{
		{"saved XDG", xdg, app},
		{"saved macOS", app, xdg},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("REX_SERVER", "unix://"+strings.ReplaceAll(tc.saved, " ", "%20"))
			if c, err := dialWatch(); err == nil {
				c.close()
				t.Fatal("no server has started yet")
			}
			check := func(want string) {
				t.Helper()
				c, err := dialWatch()
				if err != nil {
					t.Fatal(err)
				}
				defer c.close()
				var got string
				if err := c.call("test.socket", nil, &got); err != nil || got != want {
					t.Fatalf("want %q, got %q, error %v", want, got, err)
				}
			}
			fakeRexAt(t, tc.other)
			check(tc.other)
			fakeRexAt(t, tc.saved)
			check(tc.saved)
			t.Setenv("REX_SERVER", "unix://"+filepath.Join(home, "custom.sock"))
			if c, err := dialWatch(); err == nil {
				c.close()
				t.Fatal("a custom socket must stay pinned")
			}
		})
	}
}

func TestClient(t *testing.T) {
	c, err := dial(fakeRexAt(t, filepath.Join(socketDir(t), "s")))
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

// The login server can lose its last session but keep accepting connections.
// The shell's Rex server then gets the user's tabs without an event on the first.
func TestWatchLeavesEmptyServer(t *testing.T) {
	home := socketDir(t)
	run := filepath.Join(home, "run")
	t.Setenv("HOME", home)
	t.Setenv("XDG_RUNTIME_DIR", run)
	app := filepath.Join(home, "Library", "Application Support", "rex", "server.sock")
	xdg := filepath.Join(run, "rex", "server.sock")
	t.Setenv("REX_SERVER", "unix://"+xdg)
	var empty atomic.Bool
	bars := make(chan string, 4)
	server := func(path string) {
		serveRex(t, path, func(in object) object {
			switch in["method"] {
			case "session.attach_all":
				return object{}
			case "session.list":
				if path == app && empty.Load() {
					return object{"sessions": []object{}}
				}
				return object{"sessions": []object{{"session_id": "s"}}}
			case "session.view":
				return object{"windows": []object{{"focused_block_id": "b", "layers": []object{{
					"kind": "tiled", "layout": object{"block_id": "b"},
					"blocks": []object{{"block_id": "b", "creator_name": terminal, "owner": "pad"}},
				}}}}}
			case "session.list_clients":
				return object{"clients": []object{{"client_id": "pad", "info": object{"platform": "ios"}}}}
			case "session.new_split":
				if path == app {
					empty.Store(true)
				}
				if in["payload"].(object)["ratio"] != iosRatio {
					t.Error("missing iPad split ratio")
				}
				select {
				case bars <- path:
				default:
				}
				return object{}
			}
			return nil
		})
	}
	server(app)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- follow(ctx, "rex-hud", "", 50*time.Millisecond, 10*time.Millisecond) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	wantBar := func(want string) {
		t.Helper()
		select {
		case got := <-bars:
			if got != want {
				t.Fatalf("added bar on %s, want %s", got, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("no bar on %s", want)
		}
	}
	wantBar(app)
	server(xdg)
	wantBar(xdg)
}
