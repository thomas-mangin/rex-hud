package main

import (
	"errors"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	"golang.org/x/sys/unix"
)

// stats is one reading of the machine. Percentages go from 0 to 100.
type stats struct {
	cpu                  float64
	cores                []float64
	load1, load5, load15 float64
	memUsed, memTotal    uint64
	memPressure          uint32 // for macOS: 1 is normal, 2 a warning, 4 critical
	diskFree, diskTotal  uint64
	diskPct              float64
	netIn, netOut        float64 // bytes per second
	diskIn, diskOut      float64 // bytes per second, read and written
	top                  []program
}

// sampler keeps the counters of the previous reading, as CPU and network usage
// are the difference between two of them.
type sampler struct {
	times   []cpu.TimesStat
	in, out uint64
	at      time.Time

	diskIn, diskOut uint64
	diskAt          time.Time
}

func (s *sampler) read() (stats, error) {
	var st stats
	var errs []error

	times, err := cpu.Times(true)
	errs = append(errs, err)
	st.cpu, st.cores = cpuUsage(s.times, times)
	s.times = times

	if l, err := load.Avg(); err == nil {
		st.load1, st.load5, st.load15 = l.Load1, l.Load5, l.Load15
	} else {
		errs = append(errs, err)
	}
	if m, err := mem.VirtualMemory(); err == nil {
		st.memUsed, st.memTotal = m.Used, m.Total
	} else {
		errs = append(errs, err)
	}
	if p, err := unix.SysctlUint32("kern.memorystatus_vm_pressure_level"); err == nil {
		st.memPressure = p
	} else {
		errs = append(errs, err)
	}
	if d, err := disk.Usage("/"); err == nil {
		// APFS volumes share their space, so "used" is all that is not free.
		// d.Used would only count the small system volume.
		st.diskFree, st.diskTotal = d.Free, d.Total
		st.diskPct = percent(d.Total-d.Free, d.Total)
	} else {
		errs = append(errs, err)
	}

	now := time.Now()
	if disks, err := disk.IOCounters(); err == nil {
		var in, out uint64
		for _, d := range disks {
			in += d.ReadBytes
			out += d.WriteBytes
		}
		// The total goes back when a disk is removed.
		if secs := now.Sub(s.diskAt).Seconds(); !s.diskAt.IsZero() && secs > 0 && in >= s.diskIn && out >= s.diskOut {
			st.diskIn, st.diskOut = float64(in-s.diskIn)/secs, float64(out-s.diskOut)/secs
		}
		s.diskIn, s.diskOut, s.diskAt = in, out, now
	} else {
		errs = append(errs, err)
	}

	in, out, err := netBytes()
	errs = append(errs, err)
	if err == nil {
		if secs := now.Sub(s.at).Seconds(); !s.at.IsZero() && secs > 0 {
			st.netIn, st.netOut = rate(s.in, in, secs), rate(s.out, out, secs)
		}
		s.in, s.out, s.at = in, out, now
	}

	path, err := snapshotPath()
	if err == nil {
		st.top, err = topPrograms(path)
	}
	errs = append(errs, err)
	return st, errors.Join(errs...)
}

// cpuUsage returns the total and per core usage between two readings.
func cpuUsage(before, after []cpu.TimesStat) (float64, []float64) {
	cores := make([]float64, len(after))
	if len(before) != len(after) {
		return 0, cores
	}
	var busy, total float64
	for i := range after {
		b, a := before[i], after[i]
		idle := a.Idle - b.Idle
		used := (a.User - b.User) + (a.System - b.System) + (a.Nice - b.Nice)
		if used < 0 || idle < 0 || used+idle <= 0 {
			continue
		}
		cores[i] = 100 * used / (used + idle)
		busy += used
		total += used + idle
	}
	if total == 0 {
		return 0, cores
	}
	return 100 * busy / total, cores
}

// rate works on the low 32 bits, as macOS only gives those to programs without
// a special entitlement: the counters go back to zero every 4GB.
func rate(before, after uint64, secs float64) float64 {
	delta := uint32(after - before)
	if delta > 1<<31 { // more likely an interface which was removed
		return 0
	}
	return float64(delta) / secs
}

func percent(part, whole uint64) float64 {
	if whole == 0 {
		return 0
	}
	return 100 * float64(part) / float64(whole)
}
