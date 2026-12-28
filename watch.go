package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

const (
	settle  = 100 * time.Millisecond // groups the events of a single change
	recheck = time.Minute            // in case an event was missed
	retry   = 5 * time.Second
)

// watch keeps a bar in every tab, and removes them all when it is stopped. If
// only is set, it is the label or ID of the one session to work on.
func watch(only string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	unlock, err := lock()
	if err != nil {
		return err
	}
	defer unlock()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	for {
		err := follow(ctx, self, only, recheck, retry)
		if ctx.Err() != nil {
			return err
		}
		log.Printf("%v, trying again in %s", err, retry)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(retry):
		}
	}
}

// Rex started at login can use the macOS default before the shell sets
// XDG_RUNTIME_DIR. A custom socket always stays pinned.
func dialWatch() (*client, error) {
	path, err := socketPath(os.Getenv("REX_SERVER"))
	if err != nil {
		return nil, err
	}
	c, err := dialSocket(path)
	if !errors.Is(err, os.ErrNotExist) && !errors.Is(err, syscall.ECONNREFUSED) {
		return c, err
	}
	other := otherSocket(path)
	if other == "" {
		return nil, err
	}
	c, otherErr := dialSocket(other)
	if otherErr != nil {
		return nil, errors.Join(err, otherErr)
	}
	return c, nil
}

func otherSocket(path string) string {
	run := os.Getenv("XDG_RUNTIME_DIR")
	config, err := os.UserConfigDir()
	if !filepath.IsAbs(run) || err != nil {
		return ""
	}
	app := filepath.Join(config, "rex", "server.sock")
	xdg := filepath.Join(run, "rex", "server.sock")
	if app == xdg {
		return ""
	}
	switch path {
	case app:
		return xdg
	case xdg:
		return app
	}
	return ""
}

// Keep the current connection when both servers are idle.
func activeServer(path string) *client {
	c, err := dialSocket(path)
	if err != nil {
		return nil
	}
	ids, err := c.sessions("")
	if err != nil || len(ids) == 0 {
		c.close()
		return nil
	}
	return c
}

func (c *client) attach(only string) error {
	if err := c.call("session.attach_all", map[string]string{"event_scope": "session"}, nil); err != nil {
		return err
	}
	// Bars from an earlier run may be dead, or running an older version.
	return c.removeBars(only)
}

func follow(ctx context.Context, self, only string, check, idleCheck time.Duration) error {
	c, err := dialWatch()
	if err != nil {
		return err
	}
	defer func() { c.close() }() // c can change when the last session closes
	if err := c.attach(only); err != nil {
		return err
	}
	for {
		ids, err := c.sessions(only)
		if err != nil {
			return err
		}
		// A login server may stay up after the last tab moves to the
		// other server. It gets no events when that server gains tabs.
		delay := check
		if other := otherSocket(c.path); len(ids) == 0 && other != "" {
			delay = idleCheck
			if next := activeServer(other); next != nil {
				c.close()
				c = next
				if err := c.attach(only); err != nil {
					return err
				}
				continue
			}
		}
		c.reconcile(self, ids)
		select {
		case <-ctx.Done():
			return c.removeBars(only)
		case <-c.done:
			return c.err
		case <-time.After(delay):
		case <-c.changed:
			time.Sleep(settle)
			select {
			case <-c.changed:
			default:
			}
		}
	}
}

// layoutEvent tells if tabs or panes may have changed. The other events are
// ignored, as each client which connects causes some.
func layoutEvent(line []byte) bool {
	var ev struct {
		Type    string `json:"type"`
		Payload struct {
			Event struct {
				Type string `json:"type"`
			} `json:"event"`
		} `json:"payload"`
	}
	if json.Unmarshal(line, &ev) != nil {
		return false
	}
	return ev.Type == "session_created" || ev.Type == "session_destroyed" || ev.Payload.Event.Type == "session_view_changed"
}

func (c *client) reconcile(self string, ids []string) {
	c.eachView(ids, func(session string, v view) {
		var clients sessionClients
		if err := c.call("session.list_clients", map[string]string{"session_id": session}, &clients); err != nil {
			log.Print(err)
			return
		}
		for _, w := range v.Windows {
			c.updateBar(self, session, w, clients.barRatio(w))
		}
	})
}

func (c *client) updateBar(self, session string, w window, ratio float64) {
	closing, anchor := plan(w)
	// A failure here is most likely a tab closed in the meantime.
	for _, id := range closing {
		if err := c.closeBlock(session, id); err != nil {
			log.Print(err)
		}
	}
	if anchor != "" {
		if err := c.addBar(self, session, anchor, ratio); err != nil {
			log.Print(err)
		}
	}
	// A new bar is seen here on the next pass, as adding it is an event.
	if bar, under := resizeNeeded(w, ratio); bar != "" {
		if err := c.resizeBar(session, bar, under, ratio); err != nil {
			log.Print(err)
		}
	}
}

func (c *client) removeBars(only string) error {
	ids, err := c.sessions(only)
	if err != nil {
		return err
	}
	c.eachView(ids, func(session string, v view) {
		for _, w := range v.Windows {
			for _, l := range w.Layers {
				for _, b := range l.Blocks {
					if b.Label != barLabel {
						continue
					}
					if err := c.closeBlock(session, b.ID); err != nil {
						log.Print(err)
					}
				}
			}
		}
	})
	return nil
}

func (c *client) eachView(ids []string, fn func(session string, v view)) {
	for _, id := range ids {
		var v view
		if err := c.call("session.view", map[string]string{"session_id": id}, &v); err != nil {
			log.Print(err) // the session may have just been closed
			continue
		}
		fn(id, v)
	}
}

func clearBars() error {
	c, err := dial(os.Getenv("REX_SERVER"))
	if err != nil {
		return err
	}
	defer c.close()
	return c.removeBars("")
}

// lock prevents two managers from working against each other.
func lock() (func(), error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, "rex-hud.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, errors.New("another rex-hud watch is running")
	}
	return func() { f.Close() }, nil
}
