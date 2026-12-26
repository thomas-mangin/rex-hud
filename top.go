package main

import (
	"cmp"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"
)

// topCount is two lines of two, the room the figures leave in the bar.
const topCount = 4

// program is the CPU used by all the processes running the same binary.
type program struct {
	Name  string
	Procs int     // those which used some CPU
	CPU   float64 // 100 is one core
}

type process struct {
	name string
	secs float64 // CPU time since it started
}

// snapshot is what the bars share, in a file.
type snapshot struct {
	At   time.Time
	Secs map[int]float64 // CPU time by process ID
	Top  []program
}

// topPrograms returns the programs which used the most CPU, busiest first.
// Only root can read the CPU time of all processes, so it has to come from ps,
// which is setuid. There is a bar in every tab: the first one to find the
// snapshot too old runs ps, and the others use its result.
func topPrograms(path string) ([]program, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	defer f.Close() // which unlocks it
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	var old snapshot
	if json.Unmarshal(data, &old) != nil {
		old = snapshot{} // new, or cut short
	}
	now := time.Now()
	age := now.Sub(old.At)
	// The margin is for a bar whose timer is slightly early.
	if age >= 0 && age < interval-interval/10 {
		return old.Top, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), interval)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/bin/ps", "-Aceo", "pid=,time=,comm=").Output()
	if err != nil {
		return nil, err
	}
	procs := parsePS(string(out))
	next := snapshot{At: now, Secs: make(map[int]float64, len(procs))}
	for pid, p := range procs {
		next.Secs[pid] = p.secs
	}
	// After a long gap, the average would not be about now.
	if age > 0 && age < 5*interval {
		next.Top = busiest(old.Secs, procs, age.Seconds())
	}
	if data, err = json.Marshal(next); err != nil {
		return nil, err
	}
	if err := f.Truncate(0); err != nil {
		return nil, err
	}
	_, err = f.WriteAt(data, 0)
	return next.Top, err
}

func snapshotPath() (string, error) {
	dir, err := os.UserCacheDir()
	return filepath.Join(dir, "rex-hud.top"), err
}

// parsePS reads lines of process ID, CPU time as minutes:seconds, and name.
func parsePS(out string) map[int]process {
	procs := map[int]process{}
	for line := range strings.Lines(out) {
		id, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
		used, name, _ := strings.Cut(strings.TrimSpace(rest), " ")
		mins, secs, _ := strings.Cut(used, ":")
		pid, err1 := strconv.Atoi(id)
		m, err2 := strconv.ParseFloat(mins, 64)
		// Some languages have a decimal comma.
		s, err3 := strconv.ParseFloat(strings.Replace(secs, ",", ".", 1), 64)
		if err1 != nil || err2 != nil || err3 != nil {
			continue
		}
		name = strings.TrimSpace(name)
		// A process which is ending has its name in brackets.
		if strings.HasPrefix(name, "(") && strings.HasSuffix(name, ")") {
			name = name[1 : len(name)-1]
		}
		// A name can be anything, including codes the terminal would obey.
		name = strings.Map(func(r rune) rune {
			if unicode.IsPrint(r) {
				return r
			}
			return '?'
		}, name)
		procs[pid] = process{name, 60*m + s}
	}
	return procs
}

// busiest adds up the CPU used since the previous reading by program.
func busiest(before map[int]float64, procs map[int]process, secs float64) []program {
	byName := map[string]program{}
	for pid, p := range procs {
		used := p.secs - before[pid] // all of it for a new process
		if used < 0 {                // another process, with a recycled ID
			used = p.secs
		}
		if used <= 0 {
			continue
		}
		t := byName[p.name]
		byName[p.name] = program{p.name, t.Procs + 1, t.CPU + 100*used/secs}
	}
	top := make([]program, 0, len(byName))
	for _, p := range byName {
		top = append(top, p)
	}
	slices.SortFunc(top, func(a, b program) int {
		return cmp.Or(cmp.Compare(b.CPU, a.CPU), cmp.Compare(a.Name, b.Name))
	})
	return top[:min(len(top), topCount)]
}
