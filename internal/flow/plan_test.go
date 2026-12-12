package flow

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/igannytskyi/iflow/internal/agent/llm"
	"github.com/igannytskyi/iflow/internal/estate"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/method/gate"
	"github.com/igannytskyi/iflow/internal/method/meta"
)

// A plan that leaves a criterion to no unit has it served by the unit
// that completes the change: which unit makes it true is the method's to
// say, not a model's (backlog 116), and the planner is not asked again.
func TestAPlanLeavingACriterionHasItServed(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	est := estate.NewLocal()
	short := strings.Replace(plan, `"criteria":["CR-001-01","CR-001-02"]`, `"criteria":["CR-001-01"]`, 1)
	cfg := Config{Model: planned{stubModel{answer: spec}, short}, Executor: stubExecutor{}, Estate: est, Gate: gate.New(est), Person: "a test"}
	var run *Run
	run = New(cfg, repo, "make it possible to shout the greeting", func() {
		if run.View().Question != "" {
			go run.Accept()
		}
	})
	_ = run.Start(context.Background()) // carried by nothing here; the plan is what is judged
	var p meta.Plan
	if ok, err := artifact.LoadJSON(run.View().Dir, artifact.Plan, &p); !ok || err != nil {
		t.Fatalf("no plan was made: %v", err)
	}
	last := p.Units[len(p.Units)-1]
	if !slices.Contains(last.Criteria, "CR-001-02") {
		t.Errorf("the criterion left to no unit is not served by the last unit: %+v", last)
	}
}

// A plan that must write outside the specification's scope sends the
// specification back to its author, with what and why — not round its
// planner, who may not widen what the person accepted.
func TestAPlanOutsideTheScopeSendsTheSpecificationBack(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	if err := os.WriteFile(filepath.Join(repo, "main.go"), []byte("package greet\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	est := estate.NewLocal()
	var prompts []string
	asked := 0
	cfg := Config{Model: stubModel{spec, &prompts}, Planner: widePlanner{stubModel{spec, &prompts}, &asked}, Estate: est, Gate: gate.New(est), Person: "a test",
		Executor: stubExecutor{files: map[string]string{
			"shout_test.go": "package greet\n\nimport \"testing\"\n\nfunc TestShout(t *testing.T) {\n\tif Shout(\"a\") != \"HELLO, A\" {\n\t\tt.Fatal()\n\t}\n}\n",
			"greet.go":      "package greet\n\nimport \"strings\"\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n\nfunc Shout(n string) string { return strings.ToUpper(Greet(n)) }\n",
		}}}
	var run *Run
	run = New(cfg, repo, "make it possible to shout the greeting", func() {
		if v := run.View(); v.Question != "" {
			go run.Accept()
		}
	})
	_ = run.Start(context.Background())
	back := slices.ContainsFunc(prompts, func(p string) bool {
		return strings.Contains(p, "# Your previous specification") && strings.Contains(p, "must touch main.go, which the specification's scope does not hold")
	})
	if !back {
		for _, s := range run.View().Steps {
			t.Logf("%d %s", s.Area, s.Text)
		}
		t.Fatal("the author was not handed the file the plan found outside the scope")
	}
	if asked < 2 {
		t.Errorf("the planner was asked %d times: the specification sent back is planned again", asked)
	}
}

// A small change takes the short route: no planner divides it and no
// reviewer reads its plan, which is one code unit derived from the
// specification; every area still writes its document, and it lands.
func TestASmallChangeTakesTheShortRoute(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	est := estate.NewLocal()
	const short = `{"slug":"greet-doc","name":"greet-doc","statement":"Greet says what it does.","class":"C5","route":"short","prose":"Greet is documented.",
"document":{"summary":"Greet carries a comment saying what it does.","flows":["A reader of greet.go reads what Greet does."],"requirements":["FR-1 Greet has a comment saying it greets a name."]},
"criteria":[
 {"criterion":"Greet says what it does","when":"a person reads the greeting code","then":"a comment above Greet says it greets a name","plan":"required","threshold":"the person affirms it","judged_by_new_tests":false,"procedure":"human"},
 {"criterion":"Nothing else in the estate moves.","when":"the whole suite is run","then":"it stands as before","plan":"not-required","threshold":"identical","judged_by_new_tests":false,"procedure":"machine"}],
"scope":["greet.go"],"new_tests":[],"existing_tests":["greet_test.go"],
"termination":[{"condition":"it needs more than a comment","action":"stop"}]}`
	var prompts []string
	cfg := Config{
		Model: stubModel{short, &prompts},
		Executor: stubExecutor{files: map[string]string{
			"greet.go": "package greet\n\n// Greet greets a name.\nfunc Greet(n string) string { return \"Hello, \" + n }\n",
		}},
		Estate: est, Gate: gate.New(est), Person: "a test",
	}
	var run *Run
	run = New(cfg, repo, "document Greet", func() {
		if v := run.View(); v.Question != "" {
			go run.Accept()
		}
	})
	if err := run.Start(context.Background()); err != nil {
		for _, s := range run.View().Steps {
			t.Logf("%d %s", s.Area, s.Text)
		}
		t.Fatalf("it did not land: %v", err)
	}
	for _, p := range prompts {
		if strings.Contains(p, "# What the units may touch") || strings.Contains(p, "# The plan\n") {
			t.Fatal("a planner or a reviewer of the plan was asked")
		}
	}
	c, err := artifact.Load(run.View().Dir)
	if err != nil {
		t.Fatal(err)
	}
	p := c.Meta.Plan
	if p == nil || len(p.Units) != 1 || p.Planner != shortPlanner {
		t.Fatalf("the plan: %+v", p)
	}
	if !c.Meta.Specification.Short() {
		t.Error("the specification does not say it took the short route")
	}
	if _, err := os.Stat(filepath.Join(c.Dir, "reviews", "plan-1.md")); err != nil {
		t.Errorf("the plan's review is not kept: %v", err)
	}
	if rep := cfg.Gate.Check(context.Background(), c); !rep.Passed() {
		t.Errorf("it does not pass the gate: %v", rep.Problems())
	}
	if c.Meta.Landing == nil {
		t.Error("it did not land")
	}
}

// What a planner writes in another form than asked, where it can mean one
// thing only, is read as that thing: one string where a list of points is
// asked is a list of one.
func TestAPlanIsReadWhereItCanMeanOneThing(t *testing.T) {
	t.Parallel()
	var tk ticket
	if err := llm.JSON(`{"title": "t", "done_when": "the tests pass", "scope": ["a.go"]}`, &tk); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(tk.DoneWhen, points{"the tests pass"}) || !slices.Equal(tk.Scope, points{"a.go"}) {
		t.Errorf("read as %+v", tk)
	}
}

// signalling is a model that says when the planner is first asked.
type signalling struct {
	stubModel
	once    sync.Once
	planned chan struct{}
}

func (s *signalling) Ask(ctx context.Context, system, prompt string) (string, llm.Usage, error) {
	if system == plannerSystem {
		s.once.Do(func() { close(s.planned) })
	}
	return s.stubModel.Ask(ctx, system, prompt)
}

// While the person reads the specification, its plan is drafted: the
// planner is asked before the person accepts, and what it drafted is the
// plan the task is carried by.
func TestThePlanIsDraftedWhileThePersonReads(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	est := estate.NewLocal()
	m := &signalling{stubModel: stubModel{answer: spec}, planned: make(chan struct{})}
	cfg := Config{Model: m, Executor: stubExecutor{files: map[string]string{
		"shout_test.go": "package greet\n\nimport \"testing\"\n\nfunc TestShout(t *testing.T) {\n\tif Shout(\"a\") != \"HELLO, A\" {\n\t\tt.Fatal()\n\t}\n}\n",
		"greet.go":      "package greet\n\nimport \"strings\"\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n\nfunc Shout(n string) string { return strings.ToUpper(Greet(n)) }\n",
	}}, Estate: est, Gate: gate.New(est), Person: "a test"}
	var (
		mu          sync.Mutex
		aheadOfThem bool
		run         *Run
	)
	run = New(cfg, repo, "make it possible to shout the greeting", func() {
		v := run.View()
		if v.Question == "" {
			return
		}
		if v.Areas[1] != Waiting {
			go run.Accept()
			return
		}
		go func() {
			select {
			case <-m.planned:
				mu.Lock()
				aheadOfThem = true
				mu.Unlock()
			case <-time.After(10 * time.Second):
			}
			run.Accept()
		}()
	})
	if err := run.Start(context.Background()); err != nil {
		t.Fatalf("the task stopped: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !aheadOfThem {
		t.Error("the planner was not asked while the person read the specification")
	}
	if v := run.View(); v.Areas[6] != Done {
		t.Errorf("the task did not land: %v", v.Areas)
	}
}
