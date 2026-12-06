package harness

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/igannytskyi/iflow/internal/agent/llm"
)

// A check that runs out of the time it is given says so: the output it
// was cut off in reads as a failure nobody can find otherwise.
func TestACheckThatRunsOutOfTimeSaysSo(t *testing.T) {
	t.Parallel()
	ok, out := check(context.Background(), 200*time.Millisecond, t.TempDir(), []string{"sh", "-c", "echo ok one; sleep 5"})
	if ok || !strings.Contains(out, "was stopped after 200ms") || !strings.Contains(out, "did not finish") {
		t.Errorf("a check stopped by its bound said %v: %q", ok, out)
	}
	ok, out = check(context.Background(), 5*time.Second, t.TempDir(), []string{"sh", "-c", "echo FAIL; exit 1"})
	if ok || strings.Contains(out, "was stopped") {
		t.Errorf("a check that failed by itself was said stopped: %q", out)
	}
}

// Time the estate's own suite takes is not the agent's going round: an
// agent that runs a check of minutes again and again is not stopped for
// working without progress while it waits on it.
func TestWaitingOnTheCheckIsNoStall(t *testing.T) {
	ws := t.TempDir()
	ticks := filepath.Join(ws, ".ticks")
	if err := os.Mkdir(ticks, 0o755); err != nil {
		t.Fatal(err)
	}
	// Time moves only while the check runs: ten minutes a run, each run
	// leaving a mark the clock counts.
	base, was := time.Now(), clock
	clock = func() time.Time {
		marks, _ := os.ReadDir(ticks)
		return base.Add(time.Duration(len(marks)) * 10 * time.Minute)
	}
	t.Cleanup(func() { clock = was })
	turns := []llm.Message{
		calling("run_check", nil),
		calling("list_dir", map[string]string{"path": "."}),
		calling("run_check", nil),
		{Content: "done"},
	}
	var sent [][]llm.Message
	res, _ := Loop{Model: chatting{sent: &sent, turns: turns}}.Run(context.Background(),
		Task{Workspace: ws, Goal: "g", Scope: []string{"out.txt"}, BudgetUSD: 1000, Check: []string{"sh", "-c", "mktemp .ticks/t.XXXXXX >/dev/null"}},
		func(Event) {})
	if res.Terminal != Candidate {
		t.Errorf("an agent waiting on its check ended %s: %s", res.Terminal, res.Summary)
	}
}
