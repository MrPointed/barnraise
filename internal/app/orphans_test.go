package app

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/leandrodaf/barnraise/internal/ports"
)

type orphanHost struct {
	procs []ports.Proc
	cwd   map[int]string
}

func (h orphanHost) Processes(buf []ports.Proc) ([]ports.Proc, error) {
	return append(buf[:0], h.procs...), nil
}
func (h orphanHost) Cwd(pid int) string         { return h.cwd[pid] }
func (h orphanHost) Cmdline(int) []string       { return nil }
func (h orphanHost) Disk(string) (int64, int64) { return 0, 0 }

// A check a previous daemon left running in a worktree (its leader now a
// child of init or systemd) is ended when the daemon starts; a person's
// shell there, work started after the daemon, and anything outside the
// worktrees are left alone.
func TestSweepOrphansEndsAPreviousDaemonsChecks(t *testing.T) {
	e := newEnv(t)
	wt := filepath.Join(e.svc.d.DataDir, "worktrees", "demo", "I-7")
	start := time.Now()
	old := start.Add(-time.Hour)
	e.svc.d.Host = orphanHost{
		procs: []ports.Proc{
			{PID: 1, Name: "systemd"},
			{PID: 50, PPID: 1, Name: "systemd"},
			{PID: 100, PPID: 50, Name: "sh", StartedAt: old},                   // the orphaned gate
			{PID: 101, PPID: 100, Name: "python3", StartedAt: old},             // its child: ended with the group
			{PID: 200, PPID: 300, Name: "godot", StartedAt: old},               // a person's run: parent alive
			{PID: 300, PPID: 1, Name: "zsh", StartedAt: old},                   // that person's shell, elsewhere
			{PID: 400, PPID: 1, Name: "sh", StartedAt: start.Add(time.Second)}, // this daemon's
			{PID: 500, PPID: 1, Name: "sh", StartedAt: old},                    // an orphan outside the worktrees
			{PID: 600, PPID: 900, Name: "sh", StartedAt: old},                  // the exec'd daemon's previous self started it
			{PID: 900, PPID: 50, Name: "barnraise", StartedAt: old},
		},
		cwd: map[int]string{100: wt, 101: wt, 200: wt, 300: "/home/u", 400: wt, 500: "/tmp", 600: wt},
	}
	var killed []int
	ended := e.svc.SweepOrphans(start, 900, func(pid int) error { killed = append(killed, pid); return nil })
	if !slices.Equal(killed, []int{100, 600}) || len(ended) != 2 {
		t.Fatalf("killed %v (%v), want the orphaned gate 100 and the exec'd daemon's leftover 600", killed, ended)
	}
	if e.svc.SweepOrphans(start, 900, nil) != nil {
		t.Fatal("swept with no way to end a group")
	}
}
