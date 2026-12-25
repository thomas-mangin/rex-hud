package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

const (
	barLabel    = "rex-hud" // how our panes are recognised
	terminal    = "com.superlogical.terminal"
	shellFlavor = terminal + ".shell"
	// The Rex app does not draw a pane below its minimum height, five lines on
	// my Mac, so asking for almost nothing gets the thinnest bar.
	barRatio = 0.01
	rexInApp = "/Applications/Rex.app/Contents/Helpers/Rex Server.rex/Contents/MacOS/rex"
)

type view struct {
	Windows []window `json:"windows"`
}

// window is a tab.
type window struct {
	ID     string  `json:"window_id"`
	Zoomed *string `json:"zoomed_block_id"`
	Layers []layer `json:"layers"`
}

type layer struct {
	Kind   string  `json:"kind"`
	Layout node    `json:"layout"`
	Blocks []block `json:"blocks"`
}

// node is a pane, or a split holding two nodes.
type node struct {
	BlockID string `json:"block_id"`
	Split   *struct {
		ID     string  `json:"split_id"`
		Ratio  float64 `json:"ratio"`
		Before node    `json:"before"`
	} `json:"split"`
}

type block struct {
	ID      string `json:"block_id"`
	Label   string `json:"label"`
	Creator string `json:"creator_name"`
}

// plan says what a tab needs: panes to close, and the pane or split above which
// to add a bar, if any.
func plan(w window) (closing []string, anchor string) {
	var bars []string
	others, terminals := 0, 0
	for _, l := range w.Layers {
		for _, b := range l.Blocks {
			if b.Label == barLabel {
				bars = append(bars, b.ID)
				continue
			}
			others++
			if b.Creator == terminal {
				terminals++
			}
		}
	}
	switch {
	case others == 0: // a bar must not keep a tab open
		return bars, ""
	case len(bars) > 0:
		return bars[1:], ""
	case terminals == 0 || w.Zoomed != nil:
		return nil, ""
	}
	for _, l := range w.Layers {
		if l.Kind != "tiled" {
			continue
		}
		// The root of the layout, for the bar to go over all the panes.
		if l.Layout.Split != nil {
			return nil, l.Layout.Split.ID
		}
		return nil, l.Layout.BlockID
	}
	return nil, ""
}

// oversized returns the bar of a tab and a pane under it, if the bar has more
// than its share. Rex gives panes equal sizes when one is added to the tab on
// screen, which leaves the bar with half of it.
func oversized(w window) (bar, under string) {
	for _, l := range w.Layers {
		s := l.Layout.Split
		if l.Kind != "tiled" || s == nil || s.Ratio <= barRatio {
			continue
		}
		for _, b := range l.Blocks {
			if b.Label != barLabel {
				under = b.ID
			} else if b.ID == s.Before.BlockID {
				bar = b.ID
			}
		}
		if bar != "" && under != "" {
			return bar, under
		}
	}
	return "", ""
}

func rexPath() (string, error) {
	if p := os.Getenv("REX_BIN"); p != "" {
		return p, nil
	}
	if p, err := exec.LookPath("rex"); err == nil {
		return p, nil
	}
	if _, err := os.Stat(rexInApp); err == nil {
		return rexInApp, nil
	}
	return "", errors.New("rex not found: set REX_BIN to its path")
}

// call uses the rex command, which knows how to find and talk to the server.
func call(rex, session, method string, args, result any) error {
	body, err := json.Marshal(args)
	if err != nil {
		return err
	}
	argv := []string{"api", "call", "--autostart=false"}
	if session != "" {
		argv = append(argv, "-s", session)
	}
	cmd := exec.Command(rex, append(argv, method, string(body))...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("%s: %w: %s", method, err, strings.TrimSpace(stderr.String()))
	}
	if result == nil {
		return nil
	}
	return json.Unmarshal(out, result)
}

// sessions returns the ID of all sessions, or of the one called only.
func sessions(rex, only string) ([]string, error) {
	var list struct {
		Sessions []struct {
			ID    string `json:"session_id"`
			Label string `json:"label"`
		} `json:"sessions"`
	}
	if err := call(rex, "", "session.list", struct{}{}, &list); err != nil {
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

func addBar(rex, self, session, anchor string) error {
	return call(rex, session, "session.new_split", map[string]any{
		"anchor_id": anchor,
		"direction": "vertical",
		"side":      "before",
		"ratio":     barRatio,
		"focus":     false,
		"layout": map[string]any{"block": map[string]any{
			"flavor": shellFlavor,
			"label":  barLabel,
			"options": map[string]any{
				"shell":   "none",
				"command": []string{self, "bar"},
			},
		}},
	}, nil)
}

func shrink(rex, session, bar, under string) error {
	return call(rex, session, "session.resize_pane", map[string]any{
		"before_block_id": bar,
		"after_block_id":  under,
		"direction":       "vertical",
		"ratio":           barRatio,
	}, nil)
}

func closeBlock(rex, session, id string) error {
	return call(rex, session, "block.close", map[string]string{"block_id": id}, nil)
}
