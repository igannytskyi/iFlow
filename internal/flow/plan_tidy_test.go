package flow

import (
	"context"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/igannytskyi/iflow/internal/agent/llm"
	"github.com/igannytskyi/iflow/internal/estate"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/method/gate"
	"github.com/igannytskyi/iflow/internal/method/meta"
)

// untidy is the plan with what the method decides left wrong: a unit that
// writes nothing, a test file two tests units write, a tests unit naming a
// criterion the new tests do not judge, and one criterion no code serves.
const untidy = `{"approach":{"summary":"Add Shout beside Greet.","steps":["test","code"],"risks":["none"]},
"units":[
 {"title":"the shout test","kind":"tests","scope":["shout_test.go"],"criteria":["CR-001-01","CR-001-02"],"objective":"Judge shouting.","tasks":["Test that Shout(\"a\") is HELLO, A."]},
 {"title":"more shout tests","kind":"tests","scope":["shout_test.go"],"criteria":["CR-001-01"],"objective":"Judge an empty name.","tasks":["Test Shout(\"\")."]},
 {"title":"Shout","kind":"code","scope":["greet.go"],"criteria":["CR-001-01"],"objective":"Shout greets in capitals.","tasks":["Add func Shout(n string) string."],"provides":[{"file":"greet.go","name":"Shout","kind":"function","signature":"func Shout(n string) string"}]},
 {"title":"the suite stands","kind":"code","scope":[],"criteria":["CR-001-02"],"objective":"Nothing else moves.","tasks":["Run the suite."]}]}`

type untidyPlanner struct {
	stubModel
	asked *atomic.Int32
}

func (m untidyPlanner) Ask(ctx context.Context, system, prompt string) (string, llm.Usage, error) {
	if system == plannerSystem {
		m.asked.Add(1)
		return untidy, llm.Usage{Model: "stub"}, nil
	}
	return m.stubModel.Ask(ctx, system, prompt)
}

// What the method decides is mended by the framework, said, and never sent
// back to the planner.
func TestThePlanIsTidiedNotSentBack(t *testing.T) {
	t.Parallel()
	est := estate.NewLocal()
	asked := &atomic.Int32{}
	cfg := Config{Model: untidyPlanner{stubModel{answer: spec}, asked}, Executor: stubExecutor{files: map[string]string{
		"shout_test.go":     shoutFiles["shout_test.go"],
		"greet.go":          shoutFiles["greet.go"],
		"declared greet.go": "package greet\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n\nfunc Shout(n string) string { return \"\" }\n",
	}}, Estate: est, Gate: gate.New(est), Person: "a test"}
	run, _, err := carry(t, cfg)
	if err != nil {
		t.Fatalf("the task stopped: %v", err)
	}
	if asked.Load() != 1 {
		t.Errorf("the planner was asked %d times", asked.Load())
	}
	mended := slices.ContainsFunc(run.View().Steps, func(s Step) bool { return strings.Contains(s.Text, "the framework mended the plan") })
	if !mended {
		t.Error("what the framework mended was not said")
	}
	c, _ := artifact.Load(run.View().Dir)
	var tests, code []meta.WorkUnit
	for _, u := range c.Meta.Plan.Units {
		switch u.Kind {
		case meta.TestsUnit:
			tests = append(tests, u)
		case meta.CodeUnit:
			code = append(code, u)
		}
	}
	if len(tests) != 1 || !slices.Equal(tests[0].Criteria, []string{"CR-001-01"}) {
		t.Errorf("tests units %+v", tests)
	}
	if len(code) != 1 || !slices.Contains(code[0].Criteria, "CR-001-02") {
		t.Errorf("code units %+v", code)
	}
}
