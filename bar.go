package main

import (
	"errors"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"
)

const (
	interval   = 2 * time.Second
	maxHistory = 1000
)

// runBar draws until the terminal goes away. Only an interactive bar can be
// quit from the keyboard: in a Rex tab, keys typed in it by mistake are ignored.
func runBar(interactive bool) error {
	in, out := int(os.Stdin.Fd()), int(os.Stdout.Fd())
	if !term.IsTerminal(in) || !term.IsTerminal(out) {
		return errors.New("the bar needs a terminal")
	}
	old, err := term.MakeRaw(in)
	if err != nil {
		return err
	}
	defer term.Restore(in, old)
	// Alternate screen, no cursor, no line wrap.
	os.Stdout.WriteString("\x1b[?1049h\x1b[?25l\x1b[?7l")
	defer os.Stdout.WriteString("\x1b[?7h\x1b[?25h\x1b[?1049l")

	quit := make(chan struct{})
	go func() {
		defer close(quit)
		buf := make([]byte, 256)
		for {
			n, err := os.Stdin.Read(buf)
			if err != nil {
				return
			}
			if interactive && strings.ContainsAny(string(buf[:n]), "q\x03") {
				return
			}
		}
	}()
	resized := make(chan os.Signal, 1)
	signal.Notify(resized, syscall.SIGWINCH)
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGINT)

	var s sampler
	if _, err := s.read(); err != nil {
		return err
	}
	time.Sleep(200 * time.Millisecond) // usage needs two readings

	var st stats
	var history []float64
	read := func() {
		// A figure that can not be read shows as zero until it can.
		st, _ = s.read()
		history = append(history, st.cpu)
		if len(history) > maxHistory {
			history = history[1:]
		}
	}
	draw := func() {
		cols, rows, err := term.GetSize(out)
		if err != nil {
			return
		}
		os.Stdout.WriteString("\x1b[H" + strings.Join(render(st, history, cols, rows), "\r\n") + "\x1b[J")
	}
	read()
	draw()
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
			read()
			draw()
		case <-resized:
			draw()
		case <-quit:
			return nil
		case <-stop:
			return nil
		}
	}
}
