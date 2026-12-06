package service

import (
	"path/filepath"
	"testing"

	"github.com/igannytskyi/iflow/internal/agent/harness"
	"github.com/igannytskyi/iflow/internal/flow"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// A run is carried with what its start varies, unlike the settings: the
// executor's two rungs each on its own model, its review, what one agent
// is handed and its division;
// a recorded run's answers go to its tape, and the tape is closed with it.
func TestARunIsCarriedWithWhatItVaries(t *testing.T) {
	cfg := flow.Config{Executor: harness.Ladder{First: harness.Oneshot{Attempts: 2}, Then: harness.Oneshot{}}}
	tape := filepath.Join(t.TempDir(), "run.jsonl")
	got, closer, err := varied(cfg, protocol.RunVary{Executor: "claude-code:haiku", Review: 2, Pack: 32_000, Division: "whole", Record: tape})
	if err != nil {
		t.Fatal(err)
	}
	if closer == nil {
		t.Fatal("a recorded run has no tape to close")
	}
	defer closer.Close()
	l, ok := got.Executor.(harness.Ladder)
	if !ok {
		t.Fatalf("the executor is %T", got.Executor)
	}
	first, _ := l.First.(harness.Oneshot)
	if first.Attempts != 2 || first.Model == nil || first.Model.Name() != "claude-code/haiku" {
		t.Errorf("the first rung is %+v", l.First)
	}
	if got.ReviewRounds != 2 || !got.Whole || got.One || got.Bounds.Flow.PackTokens != 32_000 {
		t.Errorf("review %d, whole %v, pack %d; want 2, true, 32000", got.ReviewRounds, got.Whole, got.Bounds.Flow.PackTokens)
	}
	// A run that asks for units is divided, though the person's runs are
	// carried by one agent where it fits.
	cfg.One = true
	if got, _, err := varied(cfg, protocol.RunVary{Division: "units"}); err != nil || got.One || got.Whole {
		t.Errorf("units: one %v, whole %v, %v", got.One, got.Whole, err)
	}
	cfg.One = false
	if _, _, err := varied(cfg, protocol.RunVary{Division: "halves"}); err == nil {
		t.Error("a division that is none was taken")
	}
	// The agent on another model; Claude Code's own agent asks its model
	// outside the framework, and is not recorded but said so.
	got, _, err = varied(cfg, protocol.RunVary{Stronger: "claude-code:sonnet"})
	if err != nil {
		t.Fatal(err)
	}
	if l := got.Executor.(harness.Ladder); l.Then != (harness.ClaudeCode{Model: "sonnet"}) {
		t.Errorf("the agent is %+v", l.Then)
	}
	if _, _, err := varied(cfg, protocol.RunVary{Stronger: "claude-code:sonnet", Record: tape + "2"}); err == nil {
		t.Error("an agent that cannot be recorded was taken to record")
	}
}
