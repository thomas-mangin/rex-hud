package main

import (
	"path/filepath"
	"reflect"
	"regexp"
	"testing"
	"time"
)

func TestParsePS(t *testing.T) {
	got := parsePS("    1  89:36.61 launchd\n  541   0:01,50 Google Chrome\n 7 0:02.00 (compile)\n 8 0:00.00 a\x1b[2J\nnot a process\n")
	want := map[int]process{
		1: {"launchd", 89*60 + 36.61}, 541: {"Google Chrome", 1.5}, 7: {"compile", 2}, 8: {"a?[2J", 0}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestBusiest(t *testing.T) {
	before := map[int]float64{1: 10, 2: 10, 3: 10, 4: 50}
	got := busiest(before, map[int]process{
		1: {"go", 11}, 2: {"go", 12}, 3: {"go", 10}, // the last one was idle
		4: {"recycled", 1}, 5: {"new", 2},
	}, 2)
	want := []program{{"go", 2, 150}, {"new", 1, 100}, {"recycled", 1, 50}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestTopIsUnderTheFigures(t *testing.T) {
	st := stats{cores: make([]float64, 16), top: []program{
		{"compile", 12, 800}, {"com.apple.Virtualization.VirtualMachine", 1, 160}, {"go", 3, 80}}}
	for _, cols := range []int{97, 207} {
		lines := render(st, nil, cols, 5)
		if len(lines) != 5 {
			t.Fatalf("%d columns: %d lines", cols, len(lines))
		}
		for i, want := range map[int]string{
			3: `^ TOP {5}12 compile {20} +50% +800% │  1 com\.apple\.\S{15}… +10% +160% `,
			4: `^ +3 go +5% +80% `,
		} {
			if l := ansi.ReplaceAllString(lines[i], ""); !regexp.MustCompile(want).MatchString(l) {
				t.Errorf("%d columns: %q does not match %s", cols, l, want)
			}
		}
	}
}

func TestGraphIsNoTallerThanTheFigures(t *testing.T) {
	st := stats{cores: make([]float64, 16)}
	if n := len(render(st, []float64{100}, 207, 40)); n != 5 {
		t.Errorf("%d lines in a tall terminal, want 5", n)
	}
}

func TestSnapshotIsShared(t *testing.T) {
	path := filepath.Join(t.TempDir(), "top")
	if top, err := topPrograms(path); err != nil || top != nil {
		t.Fatalf("no usage is known from a single reading, got %v %v", top, err)
	}
	time.Sleep(interval)
	first, err := topPrograms(path)
	if err != nil || len(first) == 0 {
		t.Fatalf("got %v %v", first, err)
	}
	second, err := topPrograms(path)
	if err != nil || !reflect.DeepEqual(first, second) {
		t.Errorf("another bar got %v %v, want %v", second, err, first)
	}
	t.Log(first)
}
