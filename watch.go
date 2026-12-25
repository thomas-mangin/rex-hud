package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"os"
	"os/exec"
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
	rex, err := rexPath()
	if err != nil {
		return err
	}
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
		err := follow(ctx, rex, self, only)
		if ctx.Err() != nil {
			return removeBars(rex, only)
		}
		log.Printf("%v, trying again in %s", err, retry)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(retry):
		}
	}
}

// follow works until the server goes away or ctx is done.
func follow(ctx context.Context, rex, self, only string) error {
	// Bars from an earlier run may be dead, or running an older version.
	if err := removeBars(rex, only); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, rex, "events", "--json", "--autostart=false")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	changed := make(chan struct{}, 1)
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		readEvents(out, changed)
	}()
	defer func() {
		cmd.Process.Kill()
		<-ended
		cmd.Wait()
	}()

	tick := time.NewTicker(recheck)
	defer tick.Stop()
	for {
		if err := reconcile(ctx, rex, self, only); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ended:
			return errors.New("lost the connection to the Rex server")
		case <-tick.C:
		case <-changed:
			time.Sleep(settle)
			select {
			case <-changed:
			default:
			}
		}
	}
}

func readEvents(r io.Reader, changed chan<- struct{}) {
	lines := bufio.NewReader(r)
	for {
		line, err := lines.ReadBytes('\n')
		if err != nil {
			return
		}
		if !layoutEvent(line) {
			continue
		}
		select {
		case changed <- struct{}{}:
		default: // one is already waiting
		}
	}
}

// layoutEvent tells if tabs or panes may have changed. The other events must be
// ignored: each of our own calls to rex causes some.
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

func reconcile(ctx context.Context, rex, self, only string) error {
	return eachWindow(rex, only, func(session string, w window) {
		if ctx.Err() != nil {
			return
		}
		closing, anchor := plan(w)
		// A failure here is most likely a tab closed in the meantime.
		for _, id := range closing {
			if err := closeBlock(rex, session, id); err != nil {
				log.Print(err)
			}
		}
		if anchor != "" {
			if err := addBar(rex, self, session, anchor); err != nil {
				log.Print(err)
			}
		}
		// A new bar is seen here on the next pass, as adding it is an event.
		if bar, under := oversized(w); bar != "" {
			if err := shrink(rex, session, bar, under); err != nil {
				log.Print(err)
			}
		}
	})
}

func removeBars(rex, only string) error {
	return eachWindow(rex, only, func(session string, w window) {
		for _, l := range w.Layers {
			for _, b := range l.Blocks {
				if b.Label != barLabel {
					continue
				}
				if err := closeBlock(rex, session, b.ID); err != nil {
					log.Print(err)
				}
			}
		}
	})
}

func eachWindow(rex, only string, fn func(session string, w window)) error {
	ids, err := sessions(rex, only)
	if err != nil {
		return err
	}
	for _, id := range ids {
		var v view
		if err := call(rex, id, "session.view", struct{}{}, &v); err != nil {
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
	rex, err := rexPath()
	if err != nil {
		return err
	}
	return removeBars(rex, "")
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
