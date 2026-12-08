package harness

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/igannytskyi/iflow/internal/agent/llm"
)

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
