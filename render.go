package main

import (
	"fmt"
	"strings"
)

const (
	gaugeWidth = 20
	leftWidth  = 57 // the two columns of figures
	rightWidth = 40
	topWidth   = 44 // a program, two of them on a line after the label
	minGraph   = 20 // columns below which the graph is not worth drawing
	maxGraph   = 5  // lines, as many as the figures

	dim    = "\x1b[2m"
	bold   = "\x1b[1m"
	red    = "\x1b[31m"
	green  = "\x1b[32m"
	yellow = "\x1b[33m"
	reset  = "\x1b[0m"

	// Bytes per second. A gigabit link carries about 119M.
	idle     = 100 << 10
	netBusy  = 10 << 20
	netFull  = 80 << 20
	diskBusy = 200 << 20
	diskFull = 1 << 30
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
			seg{bold, "  DISK "}, seg{diskColour(st.diskFree), size(st.diskFree) + " free"},
			seg{bold, "  MEM"}, seg{memColour(st), fmt.Sprintf("%4.0f%%", memPct)},
		)}
	}
	load := []seg{{dim, "load "}}
	for _, l := range []float64{st.load1, st.load5, st.load15} {
		load = append(load, seg{loadColour(l, len(st.cores)), fmt.Sprintf("%.2f ", l)})
	}
	cpu := gauge("CPU", st.cpu, colour(st.cpu))
	disk := gauge("DISK", st.diskPct, diskColour(st.diskFree), seg{bold, size(st.diskFree) + " free"}, seg{dim, " of " + size(st.diskTotal)})
	mem := gauge("MEM", memPct, memColour(st), seg{"", size(st.memUsed) + " used"}, seg{dim, " of " + size(st.memTotal)})
	net := append([]seg{{bold, " NET   "}}, transfer("↓", "↑", st.netIn, st.netOut, netBusy, netFull)...)
	io := append([]seg{{bold, " I/O   "}}, transfer("R", "W", st.diskIn, st.diskOut, diskBusy, diskFull)...)
	cores := append([]seg{{bold, " CORES "}}, cores(st.cores)...)
	top := func(i int) []seg {
		if i >= len(st.top) {
			return nil
		}
		return topLine(st.top[i], len(st.cores), topWidth)
	}
	topLabel := func(i int) seg {
		if i == 0 && len(st.top) > 0 {
			return seg{bold, " TOP    "}
		}
		return seg{"", "        "}
	}

	var lines []string
	width := min(cols, leftWidth+rightWidth)
	if cols >= leftWidth+rightWidth {
		for _, l := range [][2][]seg{
			{append(cpu, load...), cores},
			{disk, io},
			{mem, net},
		} {
			lines = append(lines, fit(leftWidth, l[0]...)+fit(rightWidth, l[1]...))
		}
		// Two columns of their own, to give all the names the same room.
		for i := 0; i < topCount; i += 2 {
			var sep seg
			if i+1 < len(st.top) {
				sep = seg{dim, "│"}
			}
			lines = append(lines, fit(width-2*topWidth-1, topLabel(i))+fit(topWidth, top(i)...)+fit(1, sep)+fit(topWidth, top(i+1)...))
		}
	} else {
		for _, l := range [][]seg{append(cpu, load...), disk, mem, io, net, cores} {
			lines = append(lines, fit(width, l...))
		}
		for i := range st.top {
			lines = append(lines, fit(width, append([]seg{topLabel(i)}, top(i)...)...))
		}
	}
	if cols < width+minGraph {
		return lines[:min(rows, len(lines))]
	}
	// The graph is as high as the figures, even in a taller terminal.
	rows = min(rows, maxGraph)
	for len(lines) < rows {
		lines = append(lines, strings.Repeat(" ", width))
	}
	lines = lines[:rows]
	for i, g := range graph(history, cols-width-1, rows) {
		lines[i] += colour(100*float64(rows-i)/float64(rows)) + g + reset
	}
	return lines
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

func gauge(name string, pct float64, style string, detail ...seg) []seg {
	full := min(max(int(pct/100*gaugeWidth+0.5), 0), gaugeWidth)
	return append([]seg{
		{bold, fmt.Sprintf(" %-5s", name)},
		{style, fmt.Sprintf("%4.0f%% ", pct)},
		{style, strings.Repeat("█", full)},
		{dim, strings.Repeat("░", gaugeWidth-full) + "  "},
	}, detail...)
}

// topLine shows how many processes, their name, then their CPU usage twice: as
// a share of all the cores, and with 100% as one core.
func topLine(p program, cores, width int) []seg {
	share := p.CPU / float64(max(cores, 1))
	name := []rune(p.Name)
	room := width - 18 // the figures, and a space before the next column
	if len(name) > room {
		name = append(name[:room-1], '…')
	}
	return []seg{
		{dim, fmt.Sprintf("%3d ", p.Procs)},
		{"", fmt.Sprintf("%-*s ", room, string(name))},
		{colour(share), fmt.Sprintf("%4.0f%%", share)},
		{dim, fmt.Sprintf(" %5.0f%%", p.CPU)},
	}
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

// diskColour goes by the space left, as a large disk can be 90% full and fine.
func diskColour(free uint64) string {
	switch {
	case free < 50<<30:
		return red
	case free < 100<<30:
		return yellow
	}
	return green
}

// memColour trusts macOS over the percentage: it fills the memory on purpose,
// and what matters is if it struggles to find more.
func memColour(st stats) string {
	pct := percent(st.memUsed, st.memTotal)
	switch {
	case st.memPressure >= 4 || pct >= 95:
		return red
	case st.memPressure >= 2 || pct >= 80:
		return yellow
	}
	return green
}

// loadColour compares the load to what the cores can run.
func loadColour(load float64, cores int) string {
	switch {
	case cores == 0 || load < float64(cores):
		return dim
	case load < 2*float64(cores):
		return yellow
	}
	return red
}

func transfer(in, out string, inRate, outRate, busy, full float64) []seg {
	return []seg{
		{rateColour(inRate, busy, full), fmt.Sprintf("%s %-12s ", in, size(uint64(inRate))+"/s")},
		{rateColour(outRate, busy, full), fmt.Sprintf("%s %-12s", out, size(uint64(outRate))+"/s")},
	}
}

func rateColour(rate, busy, full float64) string {
	switch {
	case rate < idle:
		return dim
	case rate < busy:
		return green
	case rate < full:
		return yellow
	}
	return red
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
