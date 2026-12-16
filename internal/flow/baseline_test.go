package flow

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/igannytskyi/iflow/internal/agent/harness"
	"github.com/igannytskyi/iflow/internal/estate"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/method/gate"
	"github.com/igannytskyi/iflow/internal/testrun"
)

// reported is a run reported test by test: those named failed, the rest
// passed.
func reported(passed, failed []string, unbuilt string) testRun {
	t := testRun{Reported: true, Results: map[string]testrun.Outcome{}, Unbuilt: unbuilt}
	for _, n := range passed {
		t.Results[n] = testrun.Outcome{Passed: true}
	}
	for _, n := range failed {
		t.Results[n] = testrun.Outcome{}
	}
	return t
}

// A unit's check that fails only on tests that failed before its edits is
// held as passing; one failing anything else, one of the change's own
// tests, a build, or a run not reported, is not — and each test is run as
// it was before the edits once at most, no other with it.
func TestWhatFailedBeforeTheUnitIsNotTheUnits(t *testing.T) {
	var runs []string
	pre := &before{run: func(names []string) testRun {
		runs = append(runs, names...)
		return reported([]string{"TestOld"}, []string{"TestEstate", "TestEstate/real.json", "TestCriterion"}, "")
	}}
	var said []string
	for _, c := range []struct {
		after testRun
		pass  bool
	}{
		{reported([]string{"TestOld"}, []string{"TestEstate", "TestEstate/real.json"}, ""), true},
		{reported(nil, []string{"TestEstate", "TestNew"}, ""), false},
		{reported(nil, []string{"TestCriterion"}, ""), false},
		{reported(nil, []string{"TestEstate"}, "./a.go:3:1: undefined: x"), false},
		{reported([]string{"TestOld"}, nil, ""), false}, // failed with no test failing: what failed is not known
		{testRun{Out: "FAIL"}, false},                   // not reported
	} {
		judge := excusing(func() testRun { return c.after }, func(n string) bool { return n == "TestCriterion" }, pre, func(s string) { said = append(said, s) })
		if ok, _ := judge(false, ""); ok != c.pass {
			t.Errorf("held %v, want %v: %+v", ok, c.pass, c.after)
		}
	}
	judge := excusing(func() testRun { t.Fatal("a check that passed was asked of"); return testRun{} }, nil, pre, func(string) {})
	if ok, _ := judge(true, ""); !ok {
		t.Error("a check that passed was not held as passing")
	}
	if !slices.Equal(runs, []string{"TestEstate", "TestNew"}) || len(said) != 1 {
		t.Errorf("before the edits %q were run; said %v", runs, said)
	}
}

// In a run, the last unit's check that fails only on an estate test that
// failed before its edits is held as passing, the check before them run in
// a copy of its own.
func TestAUnitsCheckFailingOnlyAsTheEstateDidPasses(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	if err := os.WriteFile(filepath.Join(repo, "broken_test.go"), []byte("package greet\n\nimport \"testing\"\n\nfunc TestBroken(t *testing.T) { t.Fatal(\"broken before any change\") }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	est := estate.NewLocal()
	var judged []bool
	cfg := Config{Model: stubModel{spec, nil}, Executor: stubExecutor{judged: &judged, files: map[string]string{
		"shout_test.go": "package greet\n\nimport \"testing\"\n\nfunc TestShout(t *testing.T) {\n\tif Shout(\"a\") != \"HELLO, A\" {\n\t\tt.Fatal()\n\t}\n}\n",
		"greet.go":      "package greet\n\nimport \"strings\"\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n\nfunc Shout(n string) string { return strings.ToUpper(Greet(n)) }\n",
	}}, Estate: est, Gate: gate.New(est), Person: "a test"}
	var run *Run
	run = New(cfg, repo, "make it possible to shout the greeting", func() {
		if run.View().Question != "" {
			go run.Accept()
		}
	})
	_ = run.Start(context.Background()) // the estate's broken test stops it in assurance: that is not what is judged here
	if len(judged) == 0 || !judged[len(judged)-1] {
		t.Errorf("the last unit's check was held %v", judged)
	}
}

// A change whose tests, written first, pass on the estate as it stands asks
// for what holds already: it is closed saying so, nothing is changed, and it
// passes the gate.
func TestWhatHoldsAlreadyIsAnAnswer(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"shout_test.go": "package greet\n\nimport \"testing\"\n\nfunc TestShout(t *testing.T) {\n\tif Greet(\"a\") != \"Hello, a\" {\n\t\tt.Fatal()\n\t}\n}\n",
		"greet.go":      "package greet\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n",
	}
	var answers []string
	for _, tc := range []struct {
		name     string
		executor harness.Executor
	}{
		{"found after the unit", stubExecutor{files: files}},
		// Its tests, held as they are written, are found to hold already:
		// the agent is not told to mend them.
		{"found as its tests are written", testsFirst{stubExecutor{files: files}, &answers}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := estateFixture(t)
			est := estate.NewLocal()
			cfg := Config{Model: stubModel{answer: spec}, Estate: est, Gate: gate.New(est), Person: "a test", Executor: tc.executor}
			before, _ := os.ReadFile(filepath.Join(repo, "greet.go"))
			var run *Run
			run = New(cfg, repo, "make sure the greeting names the person", func() {
				if v := run.View(); v.Question != "" {
					go run.Accept()
				}
			})
			if err := run.Start(context.Background()); !errors.Is(err, ErrHolds) {
				t.Fatalf("ended %v", err)
			}
			if b, _ := os.ReadFile(filepath.Join(repo, "greet.go")); string(b) != string(before) {
				t.Error("something was changed")
			}
			c, _ := artifact.Load(run.View().Dir)
			if why, closed := c.Closed(); !closed || !strings.Contains(why, "holds already") {
				t.Errorf("not closed as holding already: %q", why)
			}
			if rep := cfg.Gate.Check(context.Background(), c); !rep.Passed() {
				t.Errorf("it does not pass the gate: %v", rep.Problems())
			}
		})
	}
	if len(answers) != 1 || answers[0] != "" {
		t.Errorf("tests that hold already were sent back to be mended: %q", answers)
	}
}
