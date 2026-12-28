package main

import (
	"encoding/json"
	"encoding/xml"
	"io"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/shirou/gopsutil/v4/cpu"
)

var ansi = regexp.MustCompile("\x1b\\[[0-9;]*m")

func TestRenderFitsTheTerminal(t *testing.T) {
	st := stats{cpu: 42, cores: make([]float64, 16), diskFree: 70 << 30, diskTotal: 927 << 30, diskPct: 92.4,
		memUsed: 34 << 30, memTotal: 64 << 30, netIn: 1.5e6, diskIn: 7e9}
	history := []float64{0, 50, 100, 120}
	for _, cols := range []int{1, 7, 40, 80, 96, 97, 117, 207} {
		for _, rows := range []int{0, 1, 2, 5, 9} {
			lines := render(st, history, cols, rows)
			if len(lines) > rows {
				t.Errorf("%dx%d: %d lines", cols, rows, len(lines))
			}
			for _, l := range lines {
				if n := utf8.RuneCountInString(ansi.ReplaceAllString(l, "")); n > cols {
					t.Errorf("%dx%d: line of %d columns: %q", cols, rows, n, l)
				}
			}
		}
	}
}

func TestFiguresAreInTwoColumns(t *testing.T) {
	lines := render(stats{cores: make([]float64, 16)}, nil, 207, 5)
	for i, want := range []string{"CPU.*CORES", "DISK.*I/O", "MEM.*NET"} {
		if l := ansi.ReplaceAllString(lines[i], ""); !regexp.MustCompile(want).MatchString(l) {
			t.Errorf("line %d: %q does not have %s", i, l, want)
		}
	}
}

func TestGraph(t *testing.T) {
	got := graph([]float64{0, 50, 100}, 4, 2)
	if want := []string{"   █", " ▁██"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestCPUUsage(t *testing.T) {
	before := []cpu.TimesStat{{User: 10, Idle: 10}, {User: 5, Idle: 5}}
	after := []cpu.TimesStat{{User: 11, Idle: 10}, {User: 5, Idle: 6}}
	total, cores := cpuUsage(before, after)
	if total != 50 || !reflect.DeepEqual(cores, []float64{100, 0}) {
		t.Errorf("got %v %v", total, cores)
	}
	if total, _ := cpuUsage(nil, after); total != 0 {
		t.Errorf("no usage is known from a single reading, got %v", total)
	}
}

func TestRate(t *testing.T) {
	for _, tt := range []struct {
		before, after uint64
		want          float64
	}{{100, 300, 100}, {1<<32 - 100, 100, 100}, {5000, 0, 0}} {
		if got := rate(tt.before, tt.after, 2); got != tt.want {
			t.Errorf("rate(%d, %d) = %v, want %v", tt.before, tt.after, got, tt.want)
		}
	}
}

func TestSize(t *testing.T) {
	for n, want := range map[uint64]string{0: "0B", 1023: "1023B", 1536: "1.5K", 70 << 30: "70.0G", 927 << 30: "927G"} {
		if got := size(n); got != want {
			t.Errorf("size(%d) = %s, want %s", n, got, want)
		}
	}
}

func TestPlan(t *testing.T) {
	const term = `"creator_name":"com.superlogical.terminal"`
	for name, tt := range map[string]struct {
		json, anchor string
		closing      []string
	}{
		"single pane": {`{"layers":[{"kind":"tiled","layout":{"block_id":"a"},"blocks":[{"block_id":"a",` + term + `}]}]}`, "a", nil},
		"split goes over all panes": {`{"layers":[{"kind":"tiled","layout":{"split":{"split_id":"s"}},
			"blocks":[{"block_id":"a",` + term + `},{"block_id":"b",` + term + `}]}]}`, "s", nil},
		"already there": {`{"layers":[{"kind":"tiled","layout":{"split":{"split_id":"s"}},
			"blocks":[{"block_id":"h","label":"rex-hud",` + term + `},{"block_id":"a",` + term + `}]}]}`, "", []string{}},
		"duplicate": {`{"layers":[{"kind":"tiled","layout":{"split":{"split_id":"s"}},
			"blocks":[{"block_id":"h","label":"rex-hud"},{"block_id":"i","label":"rex-hud"},{"block_id":"a",` + term + `}]}]}`, "", []string{"i"}},
		"bar alone":   {`{"layers":[{"kind":"tiled","layout":{"block_id":"h"},"blocks":[{"block_id":"h","label":"rex-hud"}]}]}`, "", []string{"h"}},
		"zoomed":      {`{"zoomed_block_id":"a","layers":[{"kind":"tiled","layout":{"block_id":"a"},"blocks":[{"block_id":"a",` + term + `}]}]}`, "", nil},
		"no terminal": {`{"layers":[{"kind":"tiled","layout":{"block_id":"a"},"blocks":[{"block_id":"a","creator_name":"x"}]}]}`, "", nil},
	} {
		var w window
		if err := json.Unmarshal([]byte(tt.json), &w); err != nil {
			t.Fatal(name, err)
		}
		closing, anchor := plan(w)
		if anchor != tt.anchor || !reflect.DeepEqual(closing, tt.closing) {
			t.Errorf("%s: got %q %q", name, closing, anchor)
		}
	}
}

func TestLayoutEvent(t *testing.T) {
	for line, want := range map[string]bool{
		`{"type":"session_created"}`:   true,
		`{"type":"session_destroyed"}`: true,
		`{"type":"session_event","payload":{"event":{"type":"session_view_changed"}}}`: true,
		`{"type":"session_event","payload":{"event":{"type":"client_connected"}}}`:     false,
		`not json`: false,
	} {
		if got := layoutEvent([]byte(line)); got != want {
			t.Errorf("%s: %v", line, got)
		}
	}
}

func TestSamplerReadsThisMachine(t *testing.T) {
	var s sampler
	if _, err := s.read(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	st, err := s.read()
	if err != nil {
		t.Fatal(err)
	}
	if len(st.cores) == 0 || st.memPressure == 0 || st.memTotal == 0 || st.diskTotal == 0 || s.in == 0 {
		t.Errorf("missing figures: %+v", st)
	}
	if s.diskIn == 0 || s.diskOut == 0 {
		t.Error("no disk I/O counters")
	}
	t.Logf("%+v in=%d out=%d", st, s.in, s.out)
}

func TestPlistIsValid(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", "/a & b/run")
	d := xml.NewDecoder(strings.NewReader(plist("/a & b/rex-hud", "unix:///tmp/<x>.sock", "/tmp/log")))
	var text []string
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if c, ok := tok.(xml.CharData); ok {
			text = append(text, string(c))
		}
	}
	for _, want := range []string{"/a & b/rex-hud", "unix:///tmp/<x>.sock", "XDG_RUNTIME_DIR", "/a & b/run"} {
		if !slices.Contains(text, want) {
			t.Errorf("%q is missing", want)
		}
	}
}

func TestResizeNeeded(t *testing.T) {
	for name, tt := range map[string]struct{ layout, bar, under string }{
		"balanced by Rex": {`{"split":{"ratio":0.5,"before":{"block_id":"h"}}}`, "h", "a"},
		"thin":            {`{"split":{"ratio":0.01,"before":{"block_id":"h"}}}`, "", ""},
		"not on top":      {`{"split":{"ratio":0.5,"before":{"block_id":"a"}}}`, "", ""},
	} {
		var w window
		if err := json.Unmarshal([]byte(`{"layers":[{"kind":"tiled","layout":`+tt.layout+
			`,"blocks":[{"block_id":"h","label":"rex-hud"},{"block_id":"a"}]}]}`), &w); err != nil {
			t.Fatal(name, err)
		}
		if bar, under := resizeNeeded(w, macRatio); bar != tt.bar || under != tt.under {
			t.Errorf("%s: got %q %q", name, bar, under)
		}
	}
}

func TestColours(t *testing.T) {
	const gb = 1 << 30
	for name, tt := range map[string]struct{ got, want string }{
		"cpu calm":            {colour(59), green},
		"cpu busy":            {colour(60), yellow},
		"cpu full":            {colour(85), red},
		"load fits":           {loadColour(15, 16), dim},
		"load over":           {loadColour(16, 16), yellow},
		"load twice over":     {loadColour(32, 16), red},
		"memory fine":         {memColour(stats{memUsed: 70 * gb, memTotal: 100 * gb, memPressure: 1}), green},
		"memory filling up":   {memColour(stats{memUsed: 80 * gb, memTotal: 100 * gb, memPressure: 1}), yellow},
		"macOS is warning":    {memColour(stats{memUsed: 50 * gb, memTotal: 100 * gb, memPressure: 2}), yellow},
		"macOS is struggling": {memColour(stats{memUsed: 50 * gb, memTotal: 100 * gb, memPressure: 4}), red},
		"disk space":          {diskColour(100 * gb), green},
		"disk space is low":   {diskColour(50 * gb), yellow},
		"disk nearly full":    {diskColour(50*gb - 1), red},
		"network idle":        {rateColour(3<<10, netBusy, netFull), dim},
		"network used":        {rateColour(1<<20, netBusy, netFull), green},
		"network busy":        {rateColour(20<<20, netBusy, netFull), yellow},
		"network full":        {rateColour(110<<20, netBusy, netFull), red},
		"disk busy":           {rateColour(500<<20, diskBusy, diskFull), yellow},
	} {
		if tt.got != tt.want {
			t.Errorf("%s: got %q, want %q", name, tt.got, tt.want)
		}
	}
}

func TestBarFollowsPaneOwner(t *testing.T) {
	var clients sessionClients
	if err := json.Unmarshal([]byte(`{
		"clients":[{"client_id":"mac","info":{"platform":"macos"}},
		           {"client_id":"pad","info":{"platform":"ios"}}]}`), &clients); err != nil {
		t.Fatal(err)
	}
	var v view
	if err := json.Unmarshal([]byte(`{
		"windows":[{"focused_block_id":"shell","layers":[{"kind":"tiled",
			"layout":{"split":{"ratio":0.01,"before":{"block_id":"hud"}}},
			"blocks":[{"block_id":"hud","label":"rex-hud","owner":"mac"},
			          {"block_id":"shell","owner":"pad"}]}]}]}`), &v); err != nil {
		t.Fatal(err)
	}
	w := v.Windows[0]
	for _, tc := range []struct {
		owner         string
		current, want float64
		resize        bool
	}{
		{"pad", 0.01, 0.16, true},
		{"pad", 0.16, 0.16, false},
		{"pad", 0.5, 0.16, true},
		{"mac", 0.16, 0.01, true},
		{"mac", 0.01, 0.01, false},
	} {
		w.Layers[0].Blocks[1].Owner = tc.owner
		w.Layers[0].Layout.Split.Ratio = tc.current
		ratio := clients.barRatio(w)
		bar, under := resizeNeeded(w, ratio)
		if ratio != tc.want || (bar == "hud" && under == "shell") != tc.resize {
			t.Errorf("%+v: ratio %v, resize %q over %q", tc, ratio, bar, under)
		}
	}
}
