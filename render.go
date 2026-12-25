package main

import (
	"fmt"
	"strings"
	"time"
)

const (
	gaugeWidth = 20
	leftWidth  = 60 // the figures, before the graph
	minGraph   = 20 // below this the graph is not worth drawing

	dim    = "\x1b[2m"
	bold   = "\x1b[1m"
	red    = "\x1b[31m"
	green  = "\x1b[32m"
	yellow = "\x1b[33m"
	reset  = "\x1b[0m"
)

var eighths = []rune(" ▁▂▃▄▅▆▇█")

// render returns the lines to show in a terminal of that size. The most
// important come first, as a short terminal only gets the first ones.
// history is the past CPU usage, oldest first.
func render(st stats, history []float64, cols, rows int) []string {
	if cols <= 0 || rows <= 0 {
		return nil
	}
	memPct := percent(st.memUsed, st.memTotal)
	if rows == 1 {
		return []string{fit(cols,
			seg{bold, " CPU"}, seg{colour(st.cpu), fmt.Sprintf("%4.0f%%", st.cpu)},
			seg{bold, "  DISK "}, seg{colour(st.diskPct), size(st.diskFree) + " free"},
			seg{bold, "  MEM"}, seg{colour(memPct), fmt.Sprintf("%4.0f%%", memPct)},
		)}
	}
	lines := [][]seg{
		gauge("CPU", st.cpu, seg{dim, fmt.Sprintf("load %.2f %.2f %.2f", st.load1, st.load5, st.load15)}),
		gauge("DISK", st.diskPct, seg{bold, size(st.diskFree) + " free"}, seg{dim, " of " + size(st.diskTotal)}),
		gauge("MEM", memPct, seg{"", size(st.memUsed) + " used"}, seg{dim, " of " + size(st.memTotal)}),
		{{bold, " NET   "}, {"", fmt.Sprintf("↓ %-12s ↑ %-12s", size(uint64(st.netIn))+"/s", size(uint64(st.netOut))+"/s")},
			{dim, "up " + duration(st.uptime)}},
		append([]seg{{bold, " CORES "}}, cores(st.cores)...),
	}
	if rows < len(lines) {
		lines = lines[:rows]
	}
	left := cols
	var plot []string
	if cols >= leftWidth+minGraph {
		left = leftWidth
		plot = graph(history, cols-leftWidth-1, len(lines))
	}
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = fit(left, l...)
		if plot != nil {
			level := 100 * float64(len(lines)-i) / float64(len(lines))
			out[i] += colour(level) + plot[i] + reset
		}
	}
	return out
}

// seg is text in one style. The two are kept apart to be able to count columns.
type seg struct{ style, text string }

// fit joins the segments and cuts or pads them to exactly width columns.
func fit(width int, segs ...seg) string {
	var b strings.Builder
	for _, s := range segs {
		r := []rune(s.text)
		if len(r) > width {
			r = r[:width]
		}
		width -= len(r)
		b.WriteString(s.style + string(r))
		if s.style != "" {
			b.WriteString(reset)
		}
	}
	b.WriteString(strings.Repeat(" ", width))
	return b.String()
}

func gauge(name string, pct float64, detail ...seg) []seg {
	full := min(max(int(pct/100*gaugeWidth+0.5), 0), gaugeWidth)
	return append([]seg{
		{bold, fmt.Sprintf(" %-5s", name)},
		{colour(pct), fmt.Sprintf("%4.0f%% ", pct)},
		{colour(pct), strings.Repeat("█", full)},
		{dim, strings.Repeat("░", gaugeWidth-full) + "  "},
	}, detail...)
}

func cores(usage []float64) []seg {
	segs := make([]seg, 0, len(usage))
	for _, pct := range usage {
		// Always at least the lowest bar, so that idle cores can be counted.
		n := min(max(int(pct/100*8+0.5), 1), 8)
		segs = append(segs, seg{colour(pct), string(eighths[n])})
	}
	return segs
}

// graph draws the latest values from the right edge, one column each.
func graph(history []float64, cols, rows int) []string {
	if len(history) > cols {
		history = history[len(history)-cols:]
	}
	out := make([]string, rows)
	for i := range out {
		base := (rows - 1 - i) * 8
		var b strings.Builder
		b.WriteString(strings.Repeat(" ", cols-len(history)))
		for _, pct := range history {
			// Never empty, to give the graph a visible floor.
			n := max(int(pct/100*float64(rows*8)+0.5), 1)
			b.WriteRune(eighths[min(max(n-base, 0), 8)])
		}
		out[i] = b.String()
	}
	return out
}

func colour(pct float64) string {
	switch {
	case pct >= 85:
		return red
	case pct >= 60:
		return yellow
	}
	return green
}

// size uses powers of 1024, as df -h does.
func size(n uint64) string {
	v, unit := float64(n), 0
	for v >= 1024 && unit < 5 {
		v /= 1024
		unit++
	}
	if unit == 0 || v >= 100 {
		return fmt.Sprintf("%.0f%c", v, "BKMGTP"[unit])
	}
	return fmt.Sprintf("%.1f%c", v, "BKMGTP"[unit])
}

func duration(d time.Duration) string {
	h := int(d.Hours())
	if h >= 24 {
		return fmt.Sprintf("%dd %dh", h/24, h%24)
	}
	return fmt.Sprintf("%dh %dm", h, int(d.Minutes())%60)
}
