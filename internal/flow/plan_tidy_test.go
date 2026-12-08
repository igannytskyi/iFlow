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
)

// untidy is the plan with what the method decides left wrong: a unit that
// writes nothing, serving a criterion no other unit serves.
const untidy = `{"approach":{"summary":"Add Shout beside Greet.","steps":["test","code"],"risks":["none"]},
"units":[
 {"title":"Shout","scope":["shout_test.go","greet.go"],"criteria":["CR-001-01"],"objective":"Shout greets in capitals.","tasks":["Test that Shout(\"a\") is HELLO, A.","Add func Shout(n string) string."]},
 {"title":"the suite stands","scope":[],"criteria":["CR-001-02"],"objective":"Nothing else moves.","tasks":["Run the suite."]}]}`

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
		"shout_test.go": shoutFiles["shout_test.go"],
		"greet.go":      shoutFiles["greet.go"],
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
	units := c.Meta.Plan.Units
	if len(units) != 1 || !slices.Equal(units[0].Criteria, []string{"CR-001-01", "CR-001-02"}) {
		t.Errorf("units %+v", units)
	}
}
