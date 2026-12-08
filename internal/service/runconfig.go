package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/igannytskyi/iflow/internal/agent/harness"
	"github.com/igannytskyi/iflow/internal/agent/llm"
	"github.com/igannytskyi/iflow/internal/agent/models"
	"github.com/igannytskyi/iflow/internal/flow"
	"github.com/igannytskyi/iflow/internal/service/protocol"
	"github.com/igannytskyi/iflow/internal/tuning"
)

// What a run is carried out with is made here, once: the person's
// settings, which are data, turned into the models and executors of a
// flow — the one place that knows both.

// RunConfig is base with what m chooses filled in: the model of each role,
// from the choice and from the environment —
//
//	IFLOW_MODEL           every role on this model, as provider:model
//	IFLOW_EXECUTOR=agent  units handed to Claude Code's own agent
//
// A role whose model cannot be had — no key, an unknown provider — falls
// back to Claude Code, and the second value says why.
func RunConfig(m models.Config, base flow.Config) (flow.Config, string) {
	base.Bounds = m.Tuning
	bounds := m.Tuning.Filled()
	base.BudgetUSD = cmp.Or(m.BudgetUSD, base.BudgetUSD, bounds.Flow.BudgetUSD)
	if m.ReviewRounds > 0 && base.ReviewRounds == 0 {
		base.ReviewRounds = m.ReviewRounds
	}
	if m.Spec == "full" {
		base.FullSpec = true
	}
	roles := m.Roles
	if all := os.Getenv("IFLOW_MODEL"); all != "" {
		roles = models.Roles{Author: all, Reviewer: all, Planner: all, Executor: all}
	}
	var problems []string
	pick := func(role, spec, effort string) llm.Model {
		md, err := m.Model(spec, effort)
		if err != nil {
			problems = append(problems, role+": "+err.Error()+" — Claude Code ("+m.FallbackModel()+") does it instead")
			return llm.ClaudeCode{Model: m.FallbackModel(), Effort: effort}
		}
		return md
	}
	base.Model = pick("author", roles.Author, m.Effort.Author)
	base.Reviewer = pick("reviewer", roles.Reviewer, m.Effort.Reviewer)
	base.Planner = pick("planner", roles.Planner, m.Effort.Planner)
	cheap := pick("executor", roles.Executor, m.Effort.Executor)
	strong := cheap
	if roles.Stronger != "" {
		strong = pick("stronger executor", roles.Stronger, m.Effort.Executor)
	}
	// A unit goes first to one question of the cheap model; what that cannot
	// carry goes to an agent that reads, runs the check and tries again.
	attempts := cmp.Or(base.Attempts, bounds.Agent.Attempts)
	base.Executor = harness.Ladder{First: harness.Oneshot{Model: cheap, Attempts: attempts, Bounds: m.Tuning.Agent}, Then: agent(strong, m.Tuning.Agent)}
	if os.Getenv("IFLOW_EXECUTOR") == "agent" {
		base.Executor = harness.ClaudeCode{Model: m.FallbackModel(), Bounds: m.Tuning.Agent}
	}
	return base, strings.Join(problems, "\n")
}

// agent is the executor that works with tools on a model, held to b:
// Claude Code's own agent for a model it runs, this method's loop for any
// other.
func agent(m llm.Model, b tuning.Agent) harness.Executor {
	switch md := m.(type) {
	case llm.ClaudeCode:
		return harness.ClaudeCode{Model: md.Model, Bounds: b}
	case harness.Chatter:
		return harness.Loop{Model: md, Bounds: b}
	}
	return harness.Oneshot{Model: m, Bounds: b}
}

// taped is cfg with every model it asks going through t: its answers
// recorded on the tape, or replayed from it. An executor that is not the
// framework's own — Claude Code's agent — cannot be taped, and is said.
func taped(cfg flow.Config, t *llm.Tape) (flow.Config, error) {
	tape := func(m llm.Model) llm.Model {
		if m == nil {
			return nil
		}
		return t.Taped(m, m.Name())
	}
	cfg.Model, cfg.Reviewer, cfg.Planner = tape(cfg.Model), tape(cfg.Reviewer), tape(cfg.Planner)
	var executor func(harness.Executor) (harness.Executor, error)
	executor = func(e harness.Executor) (harness.Executor, error) {
		switch x := e.(type) {
		case harness.Ladder:
			first, err := executor(x.First)
			if err != nil {
				return nil, err
			}
			then, err := executor(x.Then)
			if err != nil {
				return nil, err
			}
			return harness.Ladder{First: first, Then: then}, nil
		case harness.Oneshot:
			x.Model, x.Stronger = tape(x.Model), tape(x.Stronger)
			return x, nil
		case harness.Loop:
			return harness.Loop{Model: t.TapedChat(x.Model), Bounds: x.Bounds}, nil
		case nil:
			return nil, nil
		}
		return nil, fmt.Errorf("%s cannot be taped: its model is asked outside the framework", e.Name())
	}
	ex, err := executor(cfg.Executor)
	if err != nil {
		return cfg, err
	}
	cfg.Executor, cfg.Tape = ex, t
	return cfg, nil
}

// replayed is base made as RunConfig makes it, its models stand-ins that answer
// nothing: a run whose every answer comes from a tape asks none of them,
// and needs no key.
func replayed(base flow.Config) flow.Config {
	m := unasked{}
	base.Model, base.Reviewer, base.Planner = m, m, m
	attempts := cmp.Or(base.Attempts, base.Bounds.Agent.Filled().Attempts)
	base.Executor = harness.Ladder{First: harness.Oneshot{Model: m, Attempts: attempts, Bounds: base.Bounds.Agent}, Then: harness.Loop{Model: m, Bounds: base.Bounds.Agent}}
	return base
}

// unasked is a model asked nothing: in a replay, the tape answers.
type unasked struct{}

func (unasked) Name() string { return "replayed" }
func (unasked) Ask(context.Context, string, string) (string, llm.Usage, error) {
	return "", llm.Usage{}, errors.New("a replayed run asks no model")
}
func (unasked) Chat(context.Context, []llm.Message, []llm.Tool) (llm.Message, llm.Usage, error) {
	return llm.Message{}, llm.Usage{}, errors.New("a replayed run asks no model")
}

// varied is cfg as one run is carried with v, unlike the person's
// settings: its roles' models, its rounds of review, its division, its
// repeat, and every answer recorded to a tape or replayed from one. What
// is to be closed when the run ends is the second value, or nil.
func varied(cfg flow.Config, v protocol.RunVary) (flow.Config, io.Closer, error) {
	if v.Replay != "" {
		// Nothing is asked of a model: the tape answers, and which model
		// gave an answer is not asked again. No key is needed.
		cfg = replayed(cfg)
		v.Author, v.Reviewer, v.Planner, v.Executor, v.Stronger = "", "", "", "", ""
	}
	if err := vary(&cfg, v); err != nil {
		return cfg, nil, err
	}
	var tape *llm.Tape
	var err error
	switch {
	case v.Replay != "":
		tape, err = llm.Replay(v.Replay)
	case v.Record != "":
		tape, err = llm.Record(v.Record)
	default:
		return cfg, nil, nil
	}
	if err != nil {
		return cfg, nil, err
	}
	taped, err := taped(cfg, tape)
	if err != nil {
		tape.Close()
		return cfg, nil, err
	}
	return taped, tape, nil
}

// vary sets on cfg what v names.
func vary(cfg *flow.Config, v protocol.RunVary) error {
	if v.Author != "" || v.Reviewer != "" || v.Planner != "" || v.Executor != "" || v.Stronger != "" {
		m, err := models.Load()
		if err != nil {
			return err
		}
		role := func(name, spec, effort string, set func(llm.Model)) error {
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
			role("author", v.Author, m.Effort.Author, func(md llm.Model) { cfg.Model = md }),
			role("reviewer", v.Reviewer, m.Effort.Reviewer, func(md llm.Model) { cfg.Reviewer = md }),
			role("planner", v.Planner, m.Effort.Planner, func(md llm.Model) { cfg.Planner = md }),
			// The executor's rungs: the one question of the cheap model,
			// and the agent with tools that takes what that cannot carry.
			role("executor", v.Executor, m.Effort.Executor, func(md llm.Model) {
				l := cfg.Executor.(harness.Ladder)
				first, _ := l.First.(harness.Oneshot)
				first.Model = md
				l.First = first
				cfg.Executor = l
			}),
			role("stronger", v.Stronger, m.Effort.Executor, func(md llm.Model) {
				l := cfg.Executor.(harness.Ladder)
				l.Then = agent(md, cfg.Bounds.Agent)
				cfg.Executor = l
			}),
		} {
			if err != nil {
				return err
			}
		}
	}
	if v.Review < 0 || v.Attempts < 0 || v.Pack < 0 {
		return fmt.Errorf("review %d, attempts %d, pack %d: a number, one or more", v.Review, v.Attempts, v.Pack)
	}
	if v.Pack > 0 {
		cfg.Bounds.Flow.PackTokens = v.Pack
	}
	if v.Review > 0 {
		cfg.ReviewRounds = v.Review
	}
	if v.Attempts > 0 {
		cfg.Attempts = v.Attempts
	}
	switch v.Division {
	case "", "one":
		cfg.One = true // where the change fits one agent; divided by the planner where not
	case "units", "whole":
		cfg.One, cfg.Whole = false, v.Division == "whole"
	default:
		return fmt.Errorf("division %s: one — one unit, derived, where it fits one agent — units, or whole — one unit, planned, whatever its size", v.Division)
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
		cfg.RepeatTwice = v.Repeat == "twice"
	default:
		return fmt.Errorf("repeat %s: once or twice", v.Repeat)
	}
	return nil
}
