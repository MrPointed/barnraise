package outfilter

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// StalledExit is the exit code of a command stopped for making no progress,
// the code `timeout` uses.
const StalledExit = 124

// stallWatch stops a command that made no progress for idle: no output and
// no CPU time used by any process of its tree. A fixed `timeout N` either
// waits long after a command hung or kills one that was only slow on a
// loaded machine (one-more-bastion's golden replay, 97 s alone, killed at
// 300 s under load); a slow command that still works is never stopped here.
// Where the CPU time cannot be read (no /proc), it never stops anything.
type stallWatch struct {
	idle    time.Duration
	tick    time.Duration
	lastOut atomic.Int64 // unix nanoseconds of the last output
	stalled atomic.Bool
	cpu     func(root int) (int64, bool)
	now     func() time.Time
}

func newStallWatch(idle time.Duration) *stallWatch {
	w := &stallWatch{idle: idle, tick: min(5*time.Second, max(idle/4, 10*time.Millisecond)), cpu: treeCPU, now: time.Now}
	w.output()
	return w
}

// output records that the command wrote something.
func (w *stallWatch) output() { w.lastOut.Store(w.now().UnixNano()) }

// run watches the process tree of pid until ctx ends, and calls stop once
// the tree made no progress for idle.
func (w *stallWatch) run(ctx context.Context, pid int, stop func()) {
	t := time.NewTicker(w.tick)
	defer t.Stop()
	lastCPU, ok := w.cpu(pid)
	if !ok {
		return
	}
	progress := w.now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		now := w.now()
		if cpu, ok := w.cpu(pid); !ok {
			return
		} else if cpu != lastCPU {
			lastCPU, progress = cpu, now
		}
		if out := time.Unix(0, w.lastOut.Load()); out.After(progress) {
			progress = out
		}
		if now.Sub(progress) >= w.idle {
			w.stalled.Store(true)
			stop()
			return
		}
	}
}

// treeCPU is the CPU time (clock ticks) used by root and every process
// below it, from /proc; false where /proc cannot be read.
func treeCPU(root int) (int64, bool) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return 0, false
	}
	parent := map[int]int{}
	ticks := map[int]int64{}
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		ppid, cpu, ok := readStat(filepath.Join("/proc", e.Name(), "stat"))
		if !ok {
			continue
		}
		parent[pid], ticks[pid] = ppid, cpu
	}
	if _, ok := ticks[root]; !ok {
		return 0, false
	}
	var sum int64
	for pid, cpu := range ticks {
		for p, hops := pid, 0; p > 0 && hops < 64; p, hops = parent[p], hops+1 {
			if p == root {
				sum += cpu
				break
			}
		}
	}
	return sum, true
}

// readStat reads a /proc/<pid>/stat file: the parent and the CPU time of the
// process and of its children that ended.
func readStat(path string) (ppid int, cpu int64, ok bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, 0, false
	}
	return parseStat(string(b))
}

func parseStat(s string) (ppid int, cpu int64, ok bool) {
	i := strings.LastIndexByte(s, ')')
	if i < 0 {
		return 0, 0, false
	}
	f := strings.Fields(s[i+1:])
	if len(f) < 15 {
		return 0, 0, false
	}
	ppid, err := strconv.Atoi(f[1])
	if err != nil {
		return 0, 0, false
	}
	// utime, stime, and cutime, cstime: the time of children that already
	// ended moves into their parent's c-fields. A runner that starts one
	// short process after another (a godot per test file) shows its work
	// only there.
	for _, v := range f[11:15] {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return 0, 0, false
		}
		cpu += n
	}
	return ppid, cpu, true
}
