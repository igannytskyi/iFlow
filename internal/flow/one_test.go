package flow

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/igannytskyi/iflow/internal/agent/harness"
	"github.com/igannytskyi/iflow/internal/agent/llm"
	"github.com/igannytskyi/iflow/internal/estate"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/method/gate"
	"github.com/igannytskyi/iflow/internal/method/meta"
)

// shoutFiles is what one agent writes for the shout change: the test and
// the code together.
var shoutFiles = map[string]string{
	"shout_test.go": "package greet\n\nimport \"testing\"\n\nfunc TestShout(t *testing.T) {\n\tif Shout(\"a\") != \"HELLO, A\" {\n\t\tt.Fatal()\n\t}\n}\n",
	"greet.go":      "package greet\n\nimport \"strings\"\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n\nfunc Shout(n string) string { return strings.ToUpper(Greet(n)) }\n",
}

// testsBlocked is a model whose reviewer of a change unit's tests finds
// them wrong the first time it is asked, and sound after.
type testsBlocked struct {
	stubModel
	asked *atomic.Int32
}

func (m testsBlocked) Ask(ctx context.Context, system, prompt string) (string, llm.Usage, error) {
	if system == testsReviewSystem && m.asked.Add(1) == 1 {
		return `{"verdict":"insufficient","findings":[{"severity":"blocking","where":"TestShout","finding":"an empty name is not judged","suggestion":"shout an empty name too"}],"questions_for_the_person":[]}`, llm.Usage{Model: "stub"}, nil
	}
	return m.stubModel.Ask(ctx, system, prompt)
}

// carry runs the shout intent on a fresh estate, accepting what the person
// is asked, and returns the run and where it ended.
func carry(t *testing.T, cfg Config) (*Run, string, error) {
	t.Helper()
	repo := estateFixture(t)
	var run *Run
	run = New(cfg, repo, "make it possible to shout the greeting", func() {
		if v := run.View(); v.Question != "" {
			go run.Accept()
		}
	})
	err := run.Start(context.Background())
	if err != nil {
		for _, s := range run.View().Steps {
			t.Logf("%d %s", s.Area, s.Text)
		}
	}
	return run, repo, err
}

// A change that fits one agent is carried by one: a plan of one change
// unit, no planner asked, the tests and the code written together, the
// tests shown to fail before, and a reviewer who wrote neither holding
// them to the criteria — which makes the evidence independent.
func TestOneAgentCarriesAChange(t *testing.T) {
	t.Parallel()
	est := estate.NewLocal()
	var prompts, goals []string
	cfg := Config{Model: stubModel{spec, &prompts}, Executor: stubExecutor{goals: &goals, files: shoutFiles},
		Estate: est, Gate: gate.New(est), Person: "a test", One: true}
	run, repo, err := carry(t, cfg)
	if err != nil {
		t.Fatalf("the task stopped: %v", err)
	}
	for _, p := range prompts {
		if strings.Contains(p, "# What the units may touch") {
			t.Error("a planner was asked for a change one agent carries")
		}
	}
	if len(goals) != 1 || !strings.Contains(goals[0], "The criteria are ") || !strings.Contains(goals[0], "fail") {
		t.Errorf("the one agent was not handed the tests and the code to write: %q", goals)
	}
	c, err := artifact.Load(run.View().Dir)
	if err != nil {
		t.Fatal(err)
	}
	if p := c.Meta.Plan; p == nil || len(p.Units) != 1 || p.Units[0].Kind != meta.ChangeUnit {
		t.Fatalf("the plan is not one change unit: %+v", p)
	}
	u := c.Meta.Plan.Units[0]
	if !strings.Contains(strings.Join(u.Scope, " "), "shout_test.go") || !strings.Contains(strings.Join(u.Scope, " "), "greet.go") {
		t.Errorf("the change unit may not change both: %v", u.Scope)
	}
	if e := c.Meta.Execution; e == nil || len(e.Tests) != 1 || e.Tests[0].Unit != u.ID || e.Tests[0].Test != "TestShout" {
		t.Errorf("the ledger does not keep the change unit's test: %+v", c.Meta.Execution)
	}
	if b, _ := os.ReadFile(filepath.Join(c.Dir, "candidates", "CA-001-01", "failing-before.txt")); len(b) == 0 {
		t.Error("the tests were not run against the estate as it stood")
	}
	found := false
	for _, ev := range c.Meta.Assurance.Evidence {
		if ev.Producer == u.ID || strings.Contains(ev.How, "reviewer") {
			found = true
			if ev.Independence != meta.ByExecutor {
				t.Errorf("tests a reviewer found sound are not independent evidence: %+v", ev)
			}
		}
	}
	if !found {
		t.Errorf("no evidence from the change unit: %+v", c.Meta.Assurance.Evidence)
	}
	if rep := cfg.Gate.Check(context.Background(), c); !rep.Passed() {
		t.Errorf("the landed change does not pass the gate: %v", rep.Problems())
	}
	if b, _ := os.ReadFile(filepath.Join(repo, "greet.go")); !strings.Contains(string(b), "Shout") {
		t.Error("the change did not enter the estate")
	}
}

// Tests the reviewer finds wrong go back to the same agent, with what was
// found and by whom, and the change lands once they are mended.
func TestTestsTheReviewerRefusesAreMendedByTheSameAgent(t *testing.T) {
	t.Parallel()
	est := estate.NewLocal()
	var goals []string
	asked := &atomic.Int32{}
	cfg := Config{Model: testsBlocked{stubModel{answer: spec}, asked}, Executor: stubExecutor{goals: &goals, files: shoutFiles},
		Estate: est, Gate: gate.New(est), Person: "a test", One: true}
	if _, _, err := carry(t, cfg); err != nil {
		t.Fatalf("the task stopped: %v", err)
	}
	if asked.Load() < 2 {
		t.Errorf("the tests were reviewed %d times", asked.Load())
	}
	if len(goals) != 2 || !strings.Contains(goals[1], "an empty name is not judged") || !strings.Contains(goals[1], "reviewer of the tests") {
		t.Errorf("the agent was not handed what the reviewer of its tests found: %q", goals)
	}
}

// A change too large for one agent is divided as before.
func TestAChangeTooLargeForOneAgentIsDivided(t *testing.T) {
	t.Parallel()
	est := estate.NewLocal()
	var goals []string
	cfg := Config{Model: stubModel{answer: spec}, Executor: stubExecutor{goals: &goals, files: map[string]string{
		"shout_test.go":     shoutFiles["shout_test.go"],
		"greet.go":          shoutFiles["greet.go"],
		"declared greet.go": "package greet\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n\nfunc Shout(n string) string { return \"\" }\n",
	}}, Estate: est, Gate: gate.New(est), Person: "a test", One: true}
	cfg.Bounds.Flow.OneLines = 1
	run, _, err := carry(t, cfg)
	if err != nil {
		t.Fatalf("the task stopped: %v", err)
	}
	c, _ := artifact.Load(run.View().Dir)
	if p := c.Meta.Plan; p == nil || len(p.Units) < 2 {
		t.Errorf("a change too large for one agent was not divided: %+v", p)
	}
}

// Tests one agent wrote that pass on the estate as it stood judge nothing
// the change makes: what they judge holds already, and nothing is changed.
func TestTestsThatPassBeforeTheChangeHoldAlready(t *testing.T) {
	t.Parallel()
	est := estate.NewLocal()
	cfg := Config{Model: stubModel{answer: spec}, Estate: est, Gate: gate.New(est), Person: "a test", One: true,
		Executor: stubExecutor{files: map[string]string{
			"shout_test.go": "package greet\n\nimport \"testing\"\n\nfunc TestShout(t *testing.T) {\n\tif Greet(\"a\") != \"Hello, a\" {\n\t\tt.Fatal()\n\t}\n}\n",
			"greet.go":      "package greet\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n",
		}}}
	run, repo, err := carry(t, cfg)
	if !errors.Is(err, ErrHolds) {
		t.Fatalf("ended %v", err)
	}
	if _, err := os.Stat(filepath.Join(repo, "shout_test.go")); err == nil {
		t.Error("something was changed")
	}
	c, _ := artifact.Load(run.View().Dir)
	if rep := cfg.Gate.Check(context.Background(), c); !rep.Passed() {
		t.Errorf("it does not pass the gate: %v", rep.Problems())
	}
}

// The unit that completes a change checks the packages the change touches,
// not the whole suite: that runs once, in assurance.
func TestTheLastUnitChecksThePackagesItTouches(t *testing.T) {
	t.Parallel()
	est := estate.NewLocal()
	var checks []string
	cfg := Config{Model: stubModel{answer: spec}, Executor: stubExecutor{checks: &checks, files: shoutFiles},
		Estate: est, Gate: gate.New(est), Person: "a test", One: true}
	run, _, err := carry(t, cfg)
	if err != nil {
		t.Fatalf("the task stopped: %v", err)
	}
	if len(checks) != 1 || !strings.HasSuffix(checks[0], "go test -timeout=20m0s -count=1 .") {
		t.Errorf("the change unit checked %q", checks)
	}
	c, _ := artifact.Load(run.View().Dir)
	if !slices.ContainsFunc(c.Meta.Assurance.Evidence, func(e meta.Evidence) bool { return strings.Contains(e.Producer, "./...") }) {
		t.Error("the whole suite was not run in assurance")
	}
}

func TestGoPackagesAreThoseThePathsLieIn(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"internal/ui/deep/a.go", "docs/a.md"} {
		_ = os.MkdirAll(filepath.Join(dir, filepath.Dir(f)), 0o755)
		_ = os.WriteFile(filepath.Join(dir, f), nil, 0o644)
	}
	got := goPackagesNamed(dir, []string{"greet.go", "internal/ui/", "internal/flow/plan.go", "internal/flow/x_test.go", "README.md", "mise-tasks/deploy", "docs/"})
	want := []string{"go", "test", "-count=1", ".", "./internal/flow", "./internal/ui/..."}
	if !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
	if goPackagesNamed(dir, []string{"README.md", "docs/"}) != nil {
		t.Error("paths of no package named one")
	}
}

// A go test run is told the framework's bound, not stopped at go test's
// own ten minutes; one told already, and any other command, is left as it
// is.
func TestGoTestIsToldTheFrameworksBound(t *testing.T) {
	for _, c := range []struct{ in, want []string }{
		{[]string{"go", "test", "-count=1", "./..."}, []string{"go", "test", "-timeout=20m0s", "-count=1", "./..."}},
		{[]string{"go", "test", "-timeout=1m", "./..."}, []string{"go", "test", "-timeout=1m", "./..."}},
		{[]string{"go", "build", "./..."}, []string{"go", "build", "./..."}},
		{[]string{"test.sh"}, []string{"test.sh"}},
	} {
		if got := languages[0].bounded(c.in, 20*time.Minute); !slices.Equal(got, c.want) {
			t.Errorf("%q bounded is %q, want %q", c.in, got, c.want)
		}
	}
}

// leaving is one agent whose test, the first time, writes a file where it
// runs — left in the workspace by the check the agent ran — and, told so,
// writes it under its own temporary folder.
type leaving struct {
	stubExecutor
	goals *[]string
}

func (l leaving) Run(ctx context.Context, t harness.Task, emit func(harness.Event)) (harness.Result, error) {
	*l.goals = append(*l.goals, t.Goal)
	files := map[string]string{"greet.go": shoutFiles["greet.go"], "shout_test.go": shoutFiles["shout_test.go"]}
	told := strings.Contains(t.Goal, "leftover.txt")
	if !told {
		files["shout_test.go"] = "package greet\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\nfunc TestShout(t *testing.T) {\n\t_ = os.WriteFile(\"leftover.txt\", []byte(\"x\"), 0o644)\n\tif Shout(\"a\") != \"HELLO, A\" {\n\t\tt.Fatal()\n\t}\n}\n"
	}
	l.stubExecutor.files = files
	res, err := l.stubExecutor.Run(ctx, t, emit)
	if !told && err == nil {
		// The agent's own check ran the test, which left its file.
		_ = os.WriteFile(filepath.Join(t.Workspace, "leftover.txt"), []byte("x"), 0o644)
	}
	return res, err
}

// A file a test writes where it runs, left by the check, is the test's
// doing: the unit is carried again, told so, and not refused for an edit
// outside its scope.
func TestAFileATestLeavesIsTheTestsToMend(t *testing.T) {
	t.Parallel()
	est := estate.NewLocal()
	var goals []string
	cfg := Config{Model: stubModel{answer: spec}, Executor: leaving{goals: &goals},
		Estate: est, Gate: gate.New(est), Person: "a test", One: true}
	_, repo, err := carry(t, cfg)
	if err != nil {
		t.Fatalf("the task stopped: %v", err)
	}
	if len(goals) != 2 || !strings.Contains(goals[1], "wrote leftover.txt into the estate") {
		t.Fatalf("the agent was not told what its tests left: %d goals, the last %q", len(goals), goals[len(goals)-1])
	}
	if _, err := os.Stat(filepath.Join(repo, "leftover.txt")); err == nil {
		t.Error("what the test left landed")
	}
}

// The intent is what the person asked, in their words, wherever it is
// shown: the author's restatement never takes its place.
func TestTheIntentIsThePersonsOwnWords(t *testing.T) {
	t.Parallel()
	est := estate.NewLocal()
	cfg := Config{Model: stubModel{answer: spec}, Executor: stubExecutor{files: shoutFiles},
		Estate: est, Gate: gate.New(est), Person: "a test", One: true}
	run, _, err := carry(t, cfg)
	if err != nil {
		t.Fatalf("the task stopped: %v", err)
	}
	const asked = "make it possible to shout the greeting"
	c, err := artifact.Load(run.View().Dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Meta.Intent.Statement; got != asked {
		t.Errorf("the intent says %q, not what was asked", got)
	}
	if b, err := os.ReadFile(filepath.Join(run.View().Dir, artifact.ChangeFile)); err != nil || !strings.Contains(string(b), "## Intent\n\n"+asked+"\n") {
		t.Errorf("the change described does not open with what was asked:\n%s", b)
	}
}

// The intent keeps the person's words with their spelling and grammar
// mended, and never a restatement: where the author did more than mend,
// their words stand as they wrote them.
func TestTheIntentIsMendedNotRewritten(t *testing.T) {
	r := New(Config{}, t.TempDir(), "make it posible to shout the greting", func() {})
	for _, c := range []struct{ asked, want string }{
		{"Make it possible to shout the greeting.", "Make it possible to shout the greeting."},
		{"The greeting can be shouted, in capitals, by a new function.", "make it posible to shout the greting"},
		{"", "make it posible to shout the greting"},
	} {
		if got := r.askedIn(draft{Asked: c.asked}); got != c.want {
			t.Errorf("mended as %q, the intent keeps %q, want %q", c.asked, got, c.want)
		}
	}
}

// testsNeverSound is a model whose reviewer of a change unit's tests finds
// them wrong however often they are mended.
type testsNeverSound struct{ stubModel }

func (m testsNeverSound) Ask(ctx context.Context, system, prompt string) (string, llm.Usage, error) {
	if system == testsReviewSystem {
		return `{"verdict":"insufficient","findings":[{"severity":"blocking","where":"TestShout","finding":"an empty name is not judged","suggestion":"shout an empty name too"}],"questions_for_the_person":[]}`, llm.Usage{Model: "stub"}, nil
	}
	return m.stubModel.Ask(ctx, system, prompt)
}

// Tests that pass and are still found not to judge the criteria stop the
// change saying so, not as a criterion that failed.
func TestTestsNeverFoundSoundStopTheChangeSayingWhy(t *testing.T) {
	t.Parallel()
	est := estate.NewLocal()
	cfg := Config{Model: testsNeverSound{stubModel{answer: spec}}, Executor: stubExecutor{files: shoutFiles},
		Estate: est, Gate: gate.New(est), Person: "a test", One: true}
	run, _, err := carry(t, cfg)
	if err == nil {
		t.Fatal("the change landed on tests never found sound")
	}
	steps := run.View().Steps
	last := steps[len(steps)-1].Text
	if !strings.Contains(last, "the tests pass, but") || !strings.Contains(last, "an empty name is not judged") {
		t.Errorf("it stopped saying %q", last)
	}
}
