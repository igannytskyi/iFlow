package flow

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/igannytskyi/iflow/internal/agent/harness"
	"github.com/igannytskyi/iflow/internal/estate"
	"github.com/igannytskyi/iflow/internal/method/gate"
)

// seenWhere is an executor that does what the one it wraps does, and keeps
// where each unit was handed to it and what the change's file there held
// once it was done.
type seenWhere struct {
	stubExecutor
	where, held *[]string
}

func (s seenWhere) Run(ctx context.Context, t harness.Task, emit func(harness.Event)) (harness.Result, error) {
	res, err := s.stubExecutor.Run(ctx, t, emit)
	*s.where = append(*s.where, t.Workspace)
	b, _ := os.ReadFile(filepath.Join(t.Workspace, "greet.go"))
	*s.held = append(*s.held, string(b))
	return res, err
}

// An intent kept in a worktree is written there, on its own branch and
// outside the estate, which no agent writes; it lands there too, committed
// on its branch, the estate's checkout never leaving its own; and its
// worktree is gone once it has.
func TestAnIntentIsWrittenInItsWorktreeAndGoesOnceLanded(t *testing.T) {
	p := publish(t)
	root := t.TempDir()
	est := estate.NewLocal()
	var prompts, where, held []string
	cfg := Config{Model: stubModel{spec, &prompts}, Executor: seenWhere{stubExecutor{files: shoutFiles}, &where, &held},
		Estate: est, Gate: gate.New(est), Person: "a test", One: true, GitHub: p.client, Worktrees: root}
	var run *Run
	run = New(cfg, p.repo, "make it possible to shout the greeting", func() {
		if v := run.View(); v.Question != "" {
			go run.Accept()
		}
	})
	if err := run.Start(context.Background()); err != nil {
		for _, s := range run.View().Steps {
			t.Logf("%d %s", s.Area, s.Text)
		}
		t.Fatalf("the task stopped: %v", err)
	}
	if len(where) == 0 {
		t.Fatal("no unit was carried")
	}
	for i, w := range where {
		if !strings.HasPrefix(w, root) {
			t.Errorf("a unit was carried in %s, not in the intent's worktree", w)
		}
		if !strings.Contains(held[i], "Shout") {
			t.Errorf("its worktree held %q once the unit was done", held[i])
		}
	}
	if _, err := os.Stat(where[0]); err == nil {
		t.Errorf("the worktree of a change that landed is left at %s", where[0])
	}
	branch := "iflow/" + run.slug
	if got := p.git(p.bare, "show", branch+":greet.go"); !strings.Contains(got, "Shout") {
		t.Errorf("the change's branch lacks it: %q", got)
	}
	if moves := p.git(p.repo, "reflog", "HEAD"); strings.Count(moves, "\n") != 0 {
		t.Errorf("the estate's checkout moved:\n%s", moves)
	}
	if parent := p.git(p.repo, "rev-parse", branch+"^"); parent != p.first {
		t.Errorf("the change's commit is on %s, not on the estate's %s", parent, p.first)
	}
}
