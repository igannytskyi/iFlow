package models

import (
	"fmt"
	"io"

	"github.com/igannytskyi/iflow/internal/flow"
	"github.com/igannytskyi/iflow/internal/harness"
	"github.com/igannytskyi/iflow/internal/model"
	"github.com/igannytskyi/iflow/internal/protocol"
)

// Varied is cfg as one run is carried with v, unlike the person's
// settings: its roles' models, its rounds of review, its division, its
// repeat, and every answer recorded to a tape or replayed from one. What
// is to be closed when the run ends is the second value, or nil.
func Varied(cfg flow.Config, v protocol.RunVary) (flow.Config, io.Closer, error) {
	if v.Replay != "" {
		// Nothing is asked of a model: the tape answers, and which model
		// gave an answer is not asked again. No key is needed.
		cfg = Replayed(cfg)
		v.Author, v.Reviewer, v.Planner, v.Executor, v.Stronger = "", "", "", "", ""
	}
	if err := vary(&cfg, v); err != nil {
		return cfg, nil, err
	}
	var tape *model.Tape
	var err error
	switch {
	case v.Replay != "":
		tape, err = model.Replay(v.Replay)
	case v.Record != "":
		tape, err = model.Record(v.Record)
	default:
		return cfg, nil, nil
	}
	if err != nil {
		return cfg, nil, err
	}
	taped, err := Taped(cfg, tape)
	if err != nil {
		tape.Close()
		return cfg, nil, err
	}
	return taped, tape, nil
}

// vary sets on cfg what v names.
func vary(cfg *flow.Config, v protocol.RunVary) error {
	if v.Author != "" || v.Reviewer != "" || v.Planner != "" || v.Executor != "" || v.Stronger != "" {
		m, err := Load()
		if err != nil {
			return err
		}
		role := func(name, spec, effort string, set func(model.Model)) error {
			if spec == "" {
				return nil
			}
			md, err := m.Model(spec, effort)
			if err != nil {
				return fmt.Errorf("%s=%s: %w", name, spec, err)
			}
			set(md)
			return nil
		}
		if _, ok := cfg.Executor.(harness.Ladder); !ok && (v.Executor != "" || v.Stronger != "") {
			return fmt.Errorf("executor %s, stronger %s: the executor is not the ladder of a cheap question and an agent", v.Executor, v.Stronger)
		}
		for _, err := range []error{
			role("author", v.Author, "medium", func(md model.Model) { cfg.Model = md }),
			role("reviewer", v.Reviewer, "medium", func(md model.Model) { cfg.Reviewer = md }),
			role("planner", v.Planner, "medium", func(md model.Model) { cfg.Planner = md }),
			// The executor's rungs: the one question of the cheap model,
			// and the agent with tools that takes what that cannot carry.
			role("executor", v.Executor, m.Effort.Executor, func(md model.Model) {
				l := cfg.Executor.(harness.Ladder)
				first, _ := l.First.(harness.Oneshot)
				first.Model = md
				l.First = first
				cfg.Executor = l
			}),
			role("stronger", v.Stronger, m.Effort.Executor, func(md model.Model) {
				l := cfg.Executor.(harness.Ladder)
				l.Then = Agent(md)
				cfg.Executor = l
			}),
		} {
			if err != nil {
				return err
			}
		}
	}
	if v.Review < 0 || v.Attempts < 0 {
		return fmt.Errorf("review %d, attempts %d: a number, one or more", v.Review, v.Attempts)
	}
	if v.Review > 0 {
		cfg.ReviewRounds = v.Review
	}
	if v.Attempts > 0 {
		cfg.Attempts = v.Attempts
	}
	switch v.Division {
	case "":
	case "units", "whole":
		cfg.Whole = v.Division == "whole"
	default:
		return fmt.Errorf("division %s: units, or whole — one tests unit and one code unit", v.Division)
	}
	switch v.Spec {
	case "":
	case "short", "full":
		cfg.FullSpec = v.Spec == "full"
	default:
		return fmt.Errorf("spec %s: short, or full", v.Spec)
	}
	switch v.Repeat {
	case "":
	case "once", "twice":
		cfg.RepeatOnce = v.Repeat == "once"
	default:
		return fmt.Errorf("repeat %s: once or twice", v.Repeat)
	}
	return nil
}
