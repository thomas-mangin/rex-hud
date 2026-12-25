package main

const (
	barLabel    = "rex-hud" // how our panes are recognised
	terminal    = "com.superlogical.terminal"
	shellFlavor = terminal + ".shell"
	// The Rex app does not draw a pane below its minimum height, five lines on
	// my Mac, so asking for almost nothing gets the thinnest bar.
	barRatio = 0.01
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

func (c *client) addBar(self, session, anchor string) error {
	return c.call("session.new_split", map[string]any{
		"session_id": session,
		"anchor_id":  anchor,
		"direction":  "vertical",
		"side":       "before",
		"ratio":      barRatio,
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

func (c *client) shrink(session, bar, under string) error {
	return c.call("session.resize_pane", map[string]any{
		"session_id":      session,
		"before_block_id": bar,
		"after_block_id":  under,
		"direction":       "vertical",
		"ratio":           barRatio,
	}, nil)
}

func (c *client) closeBlock(session, id string) error {
	return c.call("block.close", map[string]string{"session_id": session, "block_id": id}, nil)
}
