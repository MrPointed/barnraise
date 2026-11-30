package outfilter

import (
	"context"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestIdleStopsAStuckCommandOnly(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("reads /proc")
	}
	ctx := context.Background()
	o := Options{Store: Store{Dir: t.TempDir()}, Delegate: "off", Idle: 400 * time.Millisecond}

	start := time.Now()
	res, err := RunCommand(ctx, []string{"sh", "-c", "echo started; sleep 30"}, o)
	if err != nil || res.Exit != StalledExit || !strings.Contains(res.Text, "stuck, not slow") || time.Since(start) > 10*time.Second {
		t.Fatalf("stuck: exit %d err %v after %s:\n%s", res.Exit, err, time.Since(start), res.Text)
	}
	// Silent but working (CPU in a child): never stopped.
	res, err = RunCommand(ctx, []string{"sh", "-c", "sh -c 'end=$(($(date +%s)+2)); while [ $(date +%s) -lt $end ]; do :; done'; echo done"}, o)
	if err != nil || res.Exit != 0 || !strings.Contains(res.Text, "done") {
		t.Fatalf("busy: exit %d err %v:\n%s", res.Exit, err, res.Text)
	}
	// Slow output, little CPU: never stopped.
	res, err = RunCommand(ctx, []string{"sh", "-c", "for i in 1 2 3 4 5 6; do echo step $i; sleep 0.2; done"}, o)
	if err != nil || res.Exit != 0 {
		t.Fatalf("talking: exit %d err %v:\n%s", res.Exit, err, res.Text)
	}
	// A failing command keeps its own exit code.
	res, _ = RunCommand(ctx, []string{"sh", "-c", "exit 3"}, o)
	if res.Exit != 3 {
		t.Fatalf("exit %d", res.Exit)
	}
}

func TestParseStatAndTreeCPU(t *testing.T) {
	ppid, cpu, ok := parseStat("123 (my (odd) name) S 7 123 123 0 -1 4194560 100 0 0 0 40 2 5 3 20 0 1 0 5 0 0")
	if !ok || ppid != 7 || cpu != 50 {
		t.Fatal(ppid, cpu, ok)
	}
	if _, _, ok := parseStat("no paren"); ok {
		t.Fatal("bad stat parsed")
	}
	if _, _, ok := parseStat("1 (x) S 1 2"); ok {
		t.Fatal("short stat parsed")
	}
	if _, _, ok := parseStat("1 (x) S 1 1 1 0 -1 0 0 0 0 0 a 2 0 0 20"); ok {
		t.Fatal("short stat parsed")
	}
	if _, _, ok := readStat("/nonexistent/stat"); ok {
		t.Fatal("missing file parsed")
	}
	if _, ok := treeCPU(-5); ok {
		t.Fatal("no such process")
	}
	// Without CPU readings the watch never stops anything.
	w := newStallWatch(time.Millisecond)
	w.cpu = func(int) (int64, bool) { return 0, false }
	stopped := false
	w.run(context.Background(), 1, func() { stopped = true })
	if stopped {
		t.Fatal("stopped without readings")
	}
}
