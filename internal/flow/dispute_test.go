package flow

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/igannytskyi/iflow/internal/agent/harness"
	"github.com/igannytskyi/iflow/internal/agent/llm"
	"github.com/igannytskyi/iflow/internal/estate"
	"github.com/igannytskyi/iflow/internal/method/gate"
	"github.com/igannytskyi/iflow/internal/method/meta"
)

// testsStand is a model whose arbiter finds the tests a code unit
// disputes sound, and says what they ask of the code.
type testsStand struct{ stubModel }

func (m testsStand) Ask(ctx context.Context, system, prompt string) (string, llm.Usage, error) {
	if system == disputeSystem {
		return `{"verdict":"sufficient","findings":[{"severity":"major","where":"TestShout","finding":"it asks Shout(\"a\") to be HELLO, A, as CR-001-01 says","suggestion":"return the greeting in capitals"}],"questions_for_the_person":[]}`, llm.Usage{Model: "stub"}, nil
	}
	return m.stubModel.Ask(ctx, system, prompt)
}

// disputing is an executor whose code unit says, the first time, that the
// tests are wrong, and passes them when told they stand.
type disputing struct {
	goals *[]string
	calls map[string]int
}

func (d disputing) Name() string    { return "disputing" }
func (d disputing) Version() string { return "1" }
func (d disputing) Run(_ context.Context, t harness.Task, _ func(harness.Event)) (harness.Result, error) {
	*d.goals = append(*d.goals, t.Goal)
	if t.Role == string(meta.ContractUnit) {
		return harness.Result{Terminal: harness.Candidate, Summary: "declared"}, nil
	}
	scope := t.Scope[0]
	d.calls[scope]++
	if scope == "greet.go" && d.calls[scope] == 1 {
		return harness.Result{Terminal: harness.FailedTask, Summary: "shout_test.go asks for capitals, which no greeting has", Blames: []string{"shout_test.go"}}, nil
	}
	body := map[string]string{
		"shout_test.go": shoutFiles["shout_test.go"],
		"greet.go":      shoutFiles["greet.go"],
	}[scope]
	if err := os.WriteFile(filepath.Join(t.Workspace, scope), []byte(body), 0o644); err != nil {
		return harness.Result{}, err
	}
	if slices.Contains(t.Scope, LedgerFile) {
		writeLedger(t)
	}
	return harness.Result{Terminal: harness.Candidate, Summary: "wrote " + scope}, nil
}

// A code unit's claim that the tests are wrong is arbitrated: where the
// arbiter finds they stand, they are not written again, and the code is
// carried again told so, with what they ask of it.
func TestTestsTheArbiterFindsSoundStand(t *testing.T) {
	t.Parallel()
	est := estate.NewLocal()
	var goals []string
	ex := disputing{goals: &goals, calls: map[string]int{}}
	cfg := Config{Model: testsStand{stubModel{answer: spec}}, Executor: ex, Estate: est, Gate: gate.New(est), Person: "a test"}
	_, repo, err := carry(t, cfg)
	if err != nil {
		t.Fatalf("the task stopped: %v", err)
	}
	if ex.calls["shout_test.go"] != 1 || ex.calls["greet.go"] != 2 {
		t.Errorf("carried %v: the tests once, the code twice", ex.calls)
	}
	last := goals[len(goals)-1]
	if !strings.Contains(last, "they stand") || !strings.Contains(last, "return the greeting in capitals") {
		t.Errorf("the code was not told the tests stand, and what they ask:\n%s", last)
	}
	if b, _ := os.ReadFile(filepath.Join(repo, "greet.go")); !strings.Contains(string(b), "Shout") {
		t.Error("the code did not land")
	}
}

// Where the arbiter finds the tests wrong, they are mended as it found.
func TestTestsTheArbiterFindsWrongAreMendedAsItFound(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	est := estate.NewLocal()
	var goals []string
	ex := secondTry{goals: &goals, calls: map[string]int{}, wrong: 1}
	cfg := Config{Model: stubModel{answer: spec}, Executor: ex, Estate: est, Gate: gate.New(est), Person: "a test"}
	var run *Run
	run = New(cfg, repo, "make it possible to shout the greeting", func() {
		if v := run.View(); v.Question != "" {
			go run.Accept()
		}
	})
	if err := run.Start(context.Background()); err != nil {
		t.Fatalf("the task stopped: %v", err)
	}
	for _, g := range goals {
		if strings.Contains(g, "Why you are asked again") && strings.Contains(g, "it calls what no code can give") && strings.Contains(g, "who wrote neither") {
			return
		}
	}
	t.Errorf("the tests were not handed what the arbiter found:\n%s", strings.Join(goals, "\n---\n"))
}
