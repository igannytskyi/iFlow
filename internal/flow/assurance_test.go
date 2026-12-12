package flow

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/igannytskyi/iflow/internal/estate"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/method/gate"
	"github.com/igannytskyi/iflow/internal/method/meta"
	"github.com/igannytskyi/iflow/internal/tuning"
)

// What only a person can see is affirmed by the person reading the finished
// change: no test is written for it, and the assurance asks. An affirmation
// lands the change; a refusal carries it again with what the person said,
// twice at most, and a change never affirmed does not land.
func TestAPersonAffirmsWhatOnlyAPersonCanSee(t *testing.T) {
	t.Parallel()
	human := strings.Replace(spec, `{"criterion":"Nothing else in the estate moves."`, `{"criterion":"The greeting reads well","when":"a person reads a shouted greeting","then":"it reads as a greeting, not as an error","plan":"not-required","threshold":"the person's word","judged_by_new_tests":false,"procedure":"human"},
 {"criterion":"Nothing else in the estate moves."`, 1)
	files := map[string]string{
		"shout_test.go": "package greet\n\nimport \"testing\"\n\nfunc TestShout(t *testing.T) {\n\tif Shout(\"a\") != \"HELLO, A\" {\n\t\tt.Fatal()\n\t}\n}\n",
		"greet.go":      "package greet\n\nimport \"strings\"\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n\nfunc Shout(n string) string { return strings.ToUpper(Greet(n)) }\n",
	}
	for _, tc := range []struct {
		name    string
		refuse  int // how many times the person refuses before affirming
		lands   bool
		judging int // how many times the person is asked
	}{
		{"affirmed", 0, true, 1},
		{"refused once, then affirmed", 1, true, 2},
		{"never affirmed", 99, false, 1 + tuning.Default().Flow.Refusals},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := estateFixture(t)
			est := estate.NewLocal()
			var goals []string
			cfg := Config{Model: planned{stubModel{answer: human}, humanPlan}, Executor: stubExecutor{files: files, goals: &goals}, Estate: est, Gate: gate.New(est), Person: "a test"}
			var run *Run
			judged := 0
			run = New(cfg, repo, "make it possible to shout the greeting", func() {
				v := run.View()
				if v.Question == "" {
					return
				}
				if v.Areas[5] == Waiting {
					judged++
					if !strings.Contains(v.Question, "it reads as a greeting") {
						t.Errorf("the person is not asked what they judge: %s", v.Question)
					}
					if judged > tc.refuse {
						go run.Accept()
					} else {
						go run.Refuse("it reads like an error", nil)
					}
					return
				}
				go run.Accept()
			})
			err := run.Start(context.Background())
			if judged != tc.judging {
				t.Fatalf("the person was asked to judge the finished change %d times, want %d", judged, tc.judging)
			}
			if tc.lands != (err == nil) {
				t.Fatalf("the run ended %v", err)
			}
			if tc.refuse > 0 && !slices.ContainsFunc(goals, func(g string) bool { return strings.Contains(g, "it reads like an error") }) {
				t.Error("the unit carried again was not told what the person said")
			}
			c, _ := artifact.Load(run.View().Dir)
			if tc.lands {
				if rep := cfg.Gate.Check(context.Background(), c); !rep.Passed() {
					t.Errorf("it does not pass the gate: %v", rep.Problems())
				}
				if !slices.ContainsFunc(c.Meta.Assurance.Evidence, func(e meta.Evidence) bool { return e.Kind == meta.HumanAffirmation }) {
					t.Error("the affirmation is not evidence")
				}
			} else if c.Meta.Landing != nil {
				t.Error("a change the person did not affirm landed")
			}
		})
	}
}

// Every piece of evidence a change is judged on has an id of its own: the
// last unit's tests and the whole suite are two runs, and a repeat of one
// is never set against the other. The suite is kept as its runner reported
// it, so that its repeat is set against it test by test: a toolchain's
// note, printed when it builds afresh and not when it does not, is no
// result.
func TestEveryPieceOfEvidenceHasItsOwnID(t *testing.T) {
	t.Parallel()
	est := estate.NewLocal()
	cfg := Config{Model: stubModel{answer: spec}, Executor: stubExecutor{files: shoutFiles}, Estate: est, Gate: gate.New(est), Person: "a test", One: true}
	run, _, err := carry(t, cfg)
	if err != nil {
		t.Fatalf("the task stopped: %v", err)
	}
	c, _ := artifact.Load(run.View().Dir)
	seen := map[string]string{}
	for _, e := range c.Meta.Assurance.Evidence {
		if was, ok := seen[e.ID]; ok {
			t.Errorf("%s names two pieces of evidence: %s, and %s", e.ID, was, e.Producer)
		}
		seen[e.ID] = e.Producer
	}
	if len(seen) < 2 {
		t.Errorf("the change was judged on %d piece(s) of evidence, want its tests and the whole suite", len(seen))
	}
	for _, e := range c.Meta.Assurance.Evidence {
		if e.Kind != meta.TestRun {
			continue
		}
		if _, err := os.Stat(filepath.Join(run.View().Dir, "evidence", e.ID+".report")); err != nil {
			t.Errorf("%s (%s) is not kept as its runner reported it", e.ID, e.Producer)
		}
	}
}

// A whole suite that fails only on a test of the estate's own, which
// passes run again alone, stops the change naming that test as the
// estate's to mend — not as a criterion the change failed.
func TestAnEstatesFlakyTestIsNamedNotLaidOnTheChange(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	// It fails only in company: run alone, by name, it passes.
	flaky := "package greet\n\nimport (\n\t\"flag\"\n\t\"testing\"\n)\n\nfunc TestNowAndThen(t *testing.T) {\n\tif flag.Lookup(\"test.run\").Value.String() == \"\" {\n\t\tt.Fatal(\"in company\")\n\t}\n}\n"
	if err := os.WriteFile(filepath.Join(repo, "flaky_test.go"), []byte(flaky), 0o644); err != nil {
		t.Fatal(err)
	}
	est := estate.NewLocal()
	cfg := Config{Model: stubModel{answer: spec}, Executor: stubExecutor{files: shoutFiles}, Estate: est, Gate: gate.New(est), Person: "a test", One: true}
	var run *Run
	run = New(cfg, repo, "make it possible to shout the greeting", func() {
		if run.View().Question != "" {
			go run.Accept()
		}
	})
	err := run.Start(context.Background())
	if err == nil {
		t.Fatal("the change landed on a suite that failed")
	}
	var said []string
	for _, s := range run.View().Steps {
		said = append(said, s.Text)
	}
	all := strings.Join(said, "\n")
	if !strings.Contains(all, "the estate's own TestNowAndThen failed in the whole suite and passed run again alone") {
		t.Errorf("the estate's flaky test is not named as the estate's:\n%s", all)
	}
	if strings.Contains(all, "a criterion failed") {
		t.Errorf("the estate's flaky test was laid on the change:\n%s", all)
	}
}

// Two changes in flight on the same ground: when another lands on the lines
// of a file while this one is carried out, this one stops before it is
// judged rather than undo it, and says why.
func TestAChangeOverlappingWhatMovedStopsBeforeItIsJudged(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	est := estate.NewLocal()
	other := "package greet\n\n// changed by another change\nfunc Greet(n string) string { return \"Hi, \" + n }\n"
	cfg := Config{
		Model: stubModel{answer: spec},
		Executor: stubExecutor{files: map[string]string{
			"shout_test.go": "package greet\n\nimport \"testing\"\n\nfunc TestShout(t *testing.T) {\n\tif Shout(\"a\") != \"HELLO, A\" {\n\t\tt.Fatal()\n\t}\n}\n",
			"greet.go":      "package greet\n\nimport \"strings\"\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n\nfunc Shout(n string) string { return strings.ToUpper(Greet(n)) }\n",
		}, meanwhile: func() { _ = os.WriteFile(filepath.Join(repo, "greet.go"), []byte(other), 0o644) }},
		Estate: est, Gate: gate.New(est), Person: "a test",
	}
	var run *Run
	run = New(cfg, repo, "make it possible to shout the greeting", func() {
		if v := run.View(); v.Question != "" {
			go run.Accept()
		}
	})
	err := run.Start(context.Background())
	if err == nil {
		t.Fatal("the change landed on ground that moved under it")
	}
	if v := run.View(); v.Areas[5] != Failed {
		t.Errorf("areas: %v", v.Areas)
	}
	if b, _ := os.ReadFile(filepath.Join(repo, "greet.go")); string(b) != other {
		t.Errorf("the other change was undone:\n%s", b)
	}
	if !strings.Contains(err.Error(), "greet.go was changed") && !strings.Contains(fmt.Sprint(run.View().Steps), "greet.go was changed") {
		t.Errorf("the landing does not say what moved: %v", err)
	}
}

// A change whose ground moved during its execution is judged on the ground
// as it is now, merged with what moved it, as it would land: laying its
// whole files over the estate would undo the other change, and the
// estate's test of that change would fail on the change's account.
func TestAMovedChangeIsJudgedMerged(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	est := estate.NewLocal()
	other := "// Package greet greets.\npackage greet\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n"
	itsTest := "package greet\n\nimport (\n\t\"os\"\n\t\"strings\"\n\t\"testing\"\n)\n\nfunc TestTheGreeterIsSaid(t *testing.T) {\n\tb, _ := os.ReadFile(\"greet.go\")\n\tif !strings.HasPrefix(string(b), \"// Package greet greets.\") {\n\t\tt.Fatal(\"undone\")\n\t}\n}\n"
	cfg := Config{
		Model: stubModel{answer: spec},
		Executor: stubExecutor{files: map[string]string{
			"shout_test.go": "package greet\n\nimport \"testing\"\n\nfunc TestShout(t *testing.T) {\n\tif Shout(\"a\") != \"HELLO, A\" {\n\t\tt.Fatal()\n\t}\n}\n",
			"greet.go":      "package greet\n\nimport \"strings\"\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n\nfunc Shout(n string) string { return \"HELLO, \" + strings.ToUpper(n) }\n",
		}, meanwhile: func() {
			_ = os.WriteFile(filepath.Join(repo, "greet.go"), []byte(other), 0o644)
			_ = os.WriteFile(filepath.Join(repo, "said_test.go"), []byte(itsTest), 0o644)
		}},
		Estate: est, Gate: gate.New(est), Person: "a test",
	}
	var run *Run
	run = New(cfg, repo, "make it possible to shout the greeting", func() {
		if v := run.View(); v.Question != "" {
			go run.Accept()
		}
	})
	if err := run.Start(context.Background()); err != nil {
		for _, s := range run.View().Steps {
			t.Logf("%d %s", s.Area, s.Text)
		}
		t.Fatalf("the change was judged on ground that undid the other: %v", err)
	}
	if !strings.Contains(fmt.Sprint(run.View().Steps), "judged merged with what moved it") {
		t.Error("assurance does not say the change was judged merged")
	}
}

// The agent that writes a unit's tests and the reviewer who holds them are
// told one rule, and it holds a stand-in for what a criterion names to
// judge less than the criterion states.
func TestTheTestsRuleIsToldToTheWriterAndTheReviewerAlike(t *testing.T) {
	t.Parallel()
	ask := ledgerAsk(unit{id: "WU-001-01", criteria: []string{"CR-001-01"}})
	for who, told := range map[string]string{"the writer": ask, "the reviewer": testsReviewSystem} {
		if !strings.Contains(told, testsRule) {
			t.Errorf("%s is not told the rule tests are held to", who)
		}
	}
	if !strings.Contains(testsRule, "stand-in where its criterion names the real thing") {
		t.Error("the rule does not hold a stand-in for what a criterion names to be blocking")
	}
}
