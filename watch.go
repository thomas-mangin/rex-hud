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
		err := follow(ctx, self, only)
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

// follow works until the server goes away, or until ctx is done, when it
// removes the bars.
func follow(ctx context.Context, self, only string) error {
	c, err := dial(os.Getenv("REX_SERVER"))
	if err != nil {
		return err
	}
	defer c.close()
	if err := c.call("session.attach_all", map[string]string{"event_scope": "session"}, nil); err != nil {
		return err
	}
	// Bars from an earlier run may be dead, or running an older version.
	if err := c.removeBars(only); err != nil {
		return err
	}
	tick := time.NewTicker(recheck)
	defer tick.Stop()
	for {
		if err := c.reconcile(self, only); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return c.removeBars(only)
		case <-c.done:
			return c.err
		case <-tick.C:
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
	return ev.Type == "session_created" || ev.Payload.Event.Type == "session_view_changed"
}

func (c *client) reconcile(self, only string) error {
	return c.eachWindow(only, func(session string, w window) {
		closing, anchor := plan(w)
		// A failure here is most likely a tab closed in the meantime.
		for _, id := range closing {
			if err := c.closeBlock(session, id); err != nil {
				log.Print(err)
			}
		}
		if anchor != "" {
			if err := c.addBar(self, session, anchor); err != nil {
				log.Print(err)
			}
		}
		// A new bar is seen here on the next pass, as adding it is an event.
		if bar, under := oversized(w); bar != "" {
			if err := c.shrink(session, bar, under); err != nil {
				log.Print(err)
			}
		}
	})
}

func (c *client) removeBars(only string) error {
	return c.eachWindow(only, func(session string, w window) {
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
	})
}

func (c *client) eachWindow(only string, fn func(session string, w window)) error {
	ids, err := c.sessions(only)
	if err != nil {
		return err
	}
	for _, id := range ids {
		var v view
		if err := c.call("session.view", map[string]string{"session_id": id}, &v); err != nil {
			log.Print(err) // the session may have just been closed
			continue
		}
		for _, w := range v.Windows {
			fn(id, w)
		}
	}
	return nil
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
