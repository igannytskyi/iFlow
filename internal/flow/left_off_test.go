package flow

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/igannytskyi/iflow/internal/agent/harness"
	"github.com/igannytskyi/iflow/internal/estate"
	"github.com/igannytskyi/iflow/internal/method/gate"
)

// cutOff is an agent whose model's server turns it away the first time,
// once it has written the code; the next keeps what it finds and is handed.
type cutOff struct {
	stubExecutor
	runs    *int
	found   *string
	resumed *bool
	goal    *string
}

func (e cutOff) Run(ctx context.Context, t harness.Task, emit func(harness.Event)) (harness.Result, error) {
	*e.runs++
	if *e.runs == 1 {
		_ = os.WriteFile(filepath.Join(t.Workspace, "greet.go"), []byte(shoutFiles["greet.go"]), 0o644)
		_ = os.WriteFile(filepath.Join(t.Workspace, "stray.txt"), []byte("x"), 0o644)
		return harness.Result{Terminal: harness.FailedSubstrate}, errors.New("402 Payment Required")
	}
	b, _ := os.ReadFile(filepath.Join(t.Workspace, "greet.go"))
	*e.found, *e.resumed, *e.goal = string(b), t.Resumed, t.Goal
	if _, err := os.Stat(filepath.Join(t.Workspace, "stray.txt")); err == nil {
		*e.found += "and what it may not change"
	}
	return e.stubExecutor.Run(ctx, t, emit)
}

// A unit whose agent was cut off from outside goes on, once resumed, from
// what that agent had written, and is told so.
func TestAUnitCutOffGoesOnFromWhatWasWritten(t *testing.T) {
	t.Parallel()
	est := estate.NewLocal()
	var runs int
	var found, goal string
	var resumed bool
	cfg := Config{Model: stubModel{answer: spec}, Executor: cutOff{stubExecutor{files: shoutFiles}, &runs, &found, &resumed, &goal},
		Estate: est, Gate: gate.New(est), Person: "a test", One: true}
	first, repo, err := carry(t, cfg)
	if err == nil || !strings.Contains(err.Error(), "402") {
		t.Fatalf("the run was not cut off: %v", err)
	}
	var run *Run
	run, err = Resume(cfg, repo, first.View().Dir, func() {
		if run.View().Question != "" {
			go run.Accept()
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := run.Start(context.Background()); err != nil {
		t.Fatalf("it did not land: %v", err)
	}
	if found != shoutFiles["greet.go"] || !resumed || !strings.Contains(goal, "was cut off") {
		t.Errorf("the second agent found %q, resumed %v", found, resumed)
	}
	if left, _ := filepath.Glob(filepath.Join(run.View().Dir, leftDir, "*")); len(left) != 0 {
		t.Errorf("what was left is kept once the unit is done: %v", left)
	}
}

// What was left is laid only where the same is asked on the same ground:
// over a file that has moved since, it would undo what moved it.
func TestWhatWasLeftIsLaidOnlyOnItsOwnGround(t *testing.T) {
	t.Parallel()
	write := func(dir, name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	store, ws := t.TempDir(), t.TempDir()
	write(ws, "a.go", "was")
	before, err := harness.Manifest(ws)
	if err != nil {
		t.Fatal(err)
	}
	write(ws, "a.go", "now")
	write(ws, "b.go", "new")
	if err := leaveOff(store, ws, "goal", []string{"a.go", "b.go"}, before); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		goal, ground string
		laid         bool
	}{{"goal", "was", true}, {"another goal", "was", false}, {"goal", "moved", false}} {
		ws := t.TempDir()
		write(ws, "a.go", c.ground)
		before, err := harness.Manifest(ws)
		if err != nil {
			t.Fatal(err)
		}
		laid, err := goOn(store, ws, c.goal, before)
		if err != nil || laid != c.laid {
			t.Errorf("%q on %q: laid %v, %v", c.goal, c.ground, laid, err)
		}
		b, _ := os.ReadFile(filepath.Join(ws, "a.go"))
		if want := map[bool]string{true: "now", false: c.ground}[c.laid]; string(b) != want {
			t.Errorf("%q on %q: the file is %q", c.goal, c.ground, b)
		}
	}
}
