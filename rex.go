package main

const (
	barLabel    = "rex-hud" // how our panes are recognised
	terminal    = "com.superlogical.terminal"
	shellFlavor = terminal + ".shell"
	// The Mac app enforces a minimum pane height. On iPad a 1% split
	// disappears under the pane controls. 16% fits five lines at 63 rows.
	macRatio = 0.01
	iosRatio = 0.16
)

type view struct {
	Windows []window `json:"windows"`
}

type sessionClients struct {
	Clients []struct {
		ID   string `json:"client_id"`
		Info struct {
			Platform string `json:"platform"`
		} `json:"info"`
	} `json:"clients"`
}

// window is a tab.
type window struct {
	ID      string  `json:"window_id"`
	Focused string  `json:"focused_block_id"`
	Zoomed  *string `json:"zoomed_block_id"`
	Layers  []layer `json:"layers"`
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
	Owner   string `json:"owner"`
	Creator string `json:"creator_name"`
}

// The same session can be open on both devices. Rex sizes the terminal
// for its owner, which can change without opening or closing a tab.
func (v sessionClients) barRatio(w window) float64 {
	for _, l := range w.Layers {
		for _, b := range l.Blocks {
			if b.ID != w.Focused || b.Owner == "" {
				continue
			}
			for _, c := range v.Clients {
				if c.ID == b.Owner && c.Info.Platform == "ios" {
					return iosRatio
				}
			}
		}
	}
	return macRatio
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

// Rex may balance panes after a split, or a different device may take over.
func resizeNeeded(w window, ratio float64) (bar, under string) {
	for _, l := range w.Layers {
		s := l.Layout.Split
		if l.Kind != "tiled" || s == nil || s.Ratio == ratio {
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

func (c *client) addBar(self, session, anchor string, ratio float64) error {
	return c.call("session.new_split", map[string]any{
		"session_id": session,
		"anchor_id":  anchor,
		"direction":  "vertical",
		"side":       "before",
		"ratio":      ratio,
		"focus":      false,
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

func (c *client) resizeBar(session, bar, under string, ratio float64) error {
	return c.call("session.resize_pane", map[string]any{
		"session_id":      session,
		"before_block_id": bar,
		"after_block_id":  under,
		"direction":       "vertical",
		"ratio":           ratio,
	}, nil)
}

func (c *client) closeBlock(session, id string) error {
	return c.call("block.close", map[string]string{"session_id": session, "block_id": id}, nil)
}
