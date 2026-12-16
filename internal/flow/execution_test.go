package flow

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/igannytskyi/iflow/internal/agent/harness"
	"github.com/igannytskyi/iflow/internal/agent/llm"
	"github.com/igannytskyi/iflow/internal/estate"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/method/gate"
	"github.com/igannytskyi/iflow/internal/method/meta"
)

// A unit its agent says cannot be done as planned sends the change back to
// its planner, once, with why; the plan made again is carried out and lands.
func TestAUnitThatCannotBeDoneIsPlannedAgain(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	est := estate.NewLocal()
	said := false
	var prompts []string
	cfg := Config{Model: stubModel{spec, &prompts}, Estate: est, Gate: gate.New(est), Person: "a test",
		Executor: saysCannot{stubExecutor{files: map[string]string{
			"shout_test.go": "package greet\n\nimport \"testing\"\n\nfunc TestShout(t *testing.T) {\n\tif Shout(\"a\") != \"HELLO, A\" {\n\t\tt.Fatal()\n\t}\n}\n",
			"greet.go":      "package greet\n\nimport \"strings\"\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n\nfunc Shout(n string) string { return strings.ToUpper(Greet(n)) }\n",
		}}, &said}}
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
		t.Fatalf("it did not land: %v", err)
	}
	replanned := false
	for _, p := range prompts {
		if strings.Contains(p, "Shoutify it relies on does not exist") {
			replanned = true
		}
	}
	if !replanned {
		t.Error("the planner was not handed why the unit could not be done")
	}
	dir := run.View().Dir
	if _, err := os.Stat(filepath.Join(dir, "superseded", "1", "02-plan.json")); err != nil {
		t.Error("the plan that could not be carried out was not kept")
	}
	c, _ := artifact.Load(dir)
	if rep := cfg.Gate.Check(context.Background(), c); !rep.Passed() {
		t.Errorf("it does not pass the gate: %v", rep.Problems())
	}
}

// A unit that cannot be done because what must change lies outside the
// specification's scope sends the change back to its author, not to its
// planner: no plan can mend a scope.
func TestAUnitNeedingAFileOutsideTheScopeSendsTheSpecificationBack(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	if err := os.WriteFile(filepath.Join(repo, "main.go"), []byte("package greet\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	est := estate.NewLocal()
	said := false
	var prompts []string
	cfg := Config{Model: stubModel{spec, &prompts}, Estate: est, Gate: gate.New(est), Person: "a test",
		Executor: saysOutside{stubExecutor{files: map[string]string{
			"shout_test.go": "package greet\n\nimport \"testing\"\n\nfunc TestShout(t *testing.T) {\n\tif Shout(\"a\") != \"HELLO, A\" {\n\t\tt.Fatal()\n\t}\n}\n",
			"greet.go":      "package greet\n\nimport \"strings\"\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n\nfunc Shout(n string) string { return strings.ToUpper(Greet(n)) }\n",
		}}, &said}}
	var run *Run
	run = New(cfg, repo, "make it possible to shout the greeting", func() {
		if v := run.View(); v.Question != "" {
			go run.Accept()
		}
	})
	_ = run.Start(context.Background())
	back := false
	for _, p := range prompts {
		if strings.Contains(p, "# Your previous specification") && strings.Contains(p, "it needs main.go changed, which the specification's scope does not hold") {
			back = true
		}
	}
	if !back {
		for _, s := range run.View().Steps {
			t.Logf("%d %s", s.Area, s.Text)
		}
		t.Error("the author was not handed the file outside the scope")
	}
}

// What an agent writes is put in the estate's one form before it is kept:
// form is not the agent's to spend turns on.
func TestACandidateIsKeptInTheEstatesForm(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"shout_test.go": "package greet\n\nimport \"testing\"\n\nfunc TestShout(t *testing.T) {\n\tif Shout(\"a\") != \"HELLO, A\" {\n\t\tt.Fatal()\n\t}\n}\n",
		"greet.go":      "package greet\n\nimport \"strings\"\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n\nfunc Shout(n string) string {\nreturn strings.ToUpper(Greet(n))\n}\n",
	}
	repo := estateFixture(t)
	est := estate.NewLocal()
	cfg := Config{Model: stubModel{answer: spec}, Executor: stubExecutor{files: files}, Estate: est, Gate: gate.New(est), Person: "a test"}
	var run *Run
	run = New(cfg, repo, "make it possible to shout the greeting", func() {
		if run.View().Question != "" {
			go run.Accept()
		}
	})
	if err := run.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(repo, "greet.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "\n\treturn strings.ToUpper") {
		t.Errorf("what entered is not in gofmt's form:\n%s", b)
	}
}

// What a unit reads, as its plan says, is handed whole to its agent.
func TestWhatAUnitReadsIsHanded(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	est := estate.NewLocal()
	r := &Run{repo: repo, cfg: Config{Estate: est}}
	p := r.pack(unit{scope: []string{"shout.go"}, reads: []string{"greet.go"}}, est.Repo(repo), nil, 16000)
	if !strings.Contains(p.String(), "Read: greet.go") || !strings.Contains(p.String(), "func Greet") {
		t.Errorf("what the unit reads was not handed:\n%s", p.String())
	}
}

// A unit is handed what its copy of the estate holds — the candidates it is
// carried on, and no others: the tests it must pass whole, what the units
// before it wrote by path, and nothing of a unit it does not wait for.
func TestAUnitIsHandedWhatItIsCarriedOn(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	est := estate.NewLocal()
	keep := func(rel, body string) string {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	tests := keep("shout_test.go", "package greet\n\nfunc TestShout(t *testing.T) {}\n")
	upper := keep("upper.go", "package greet\n\nfunc Upper(s string) string { return s }\n")
	other := keep("other.go", "package greet\n\nfunc Other() {}\n")
	r := &Run{repo: repo, cfg: Config{Estate: est}, units: []unit{
		{id: "WU-1", scope: []string{"shout_test.go"}},
		{id: "WU-2", scope: []string{"upper.go"}},
		{id: "WU-3", scope: []string{"other.go"}},
		{id: "WU-4", scope: []string{"shout.go"}},
	}, ledger: []meta.TestRecord{{Test: "TestShout", File: "shout_test.go", Criterion: "CR-1", Unit: "WU-1"}}}
	on := []onto{{0, tests}, {1, upper}}
	ws, err := harness.Snapshot(repo, tests, upper)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(ws)
	got := r.pack(r.units[3], est.Repo(repo).Over(ws), on, 16000).String()
	for _, want := range []string{"shout_test.go   (WU-1)", "upper.go   (WU-2)"} {
		if !strings.Contains(got, want) {
			t.Errorf("the pack lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "other.go") {
		t.Errorf("the pack holds a candidate the unit is not carried on:\n%s", got)
	}
	_ = other // kept, as WU-3's candidate is, but not under WU-4
}

// A file only read that would crowd out what is left is handed by its
// outline, so that what an agent is handed stays within its budget.
func TestAPackKeepsToItsBudget(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	long := "package greet\n\n"
	for i := range 400 {
		long += fmt.Sprintf("func F%d() int { return %d }\n", i, i)
	}
	if err := os.WriteFile(filepath.Join(repo, "long.go"), []byte(long), 0o644); err != nil {
		t.Fatal(err)
	}
	est := estate.NewLocal()
	r := &Run{repo: repo, cfg: Config{Estate: est}}
	p := r.pack(unit{scope: []string{"greet.go"}, reads: []string{"long.go"}}, est.Repo(repo), nil, 2000)
	if p.Tokens() > 2000 {
		t.Errorf("handed %d tokens against a budget of 2000:\n%s", p.Tokens(), p.String())
	}
	if !strings.Contains(p.String(), "func Greet") {
		t.Errorf("the file to change was not handed whole:\n%s", p.String())
	}
}

// Every unit's agent builds from the specification's own decisions — its
// requirements and interfaces, and for the tests its test strategy — so
// that what the tests check and what the code does are decided once.
func TestEveryAgentIsHandedTheSpecificationsDecisions(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	est := estate.NewLocal()
	var goals []string
	files := map[string]string{
		"shout_test.go": "package greet\n\nimport \"testing\"\n\nfunc TestShout(t *testing.T) {\n\tif Shout(\"a\") != \"HELLO, A\" {\n\t\tt.Fatal()\n\t}\n}\n",
		"greet.go":      "package greet\n\nimport \"strings\"\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n\nfunc Shout(n string) string { return strings.ToUpper(Greet(n)) }\n",
	}
	cfg := Config{Model: stubModel{answer: spec}, Executor: stubExecutor{files: files, goals: &goals}, Estate: est, Gate: gate.New(est), Person: "a test"}
	var run *Run
	run = New(cfg, repo, "make it possible to shout the greeting", func() {
		if run.View().Question != "" {
			go run.Accept()
		}
	})
	if err := run.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(goals) == 0 {
		t.Fatal("no unit was carried")
	}
	for i, g := range goals {
		if !strings.Contains(g, "What the specification decides") || !strings.Contains(g, "func Shout(n string) string") || !strings.Contains(g, "A shouted greeting is the greeting in capitals") {
			t.Errorf("unit %d was not handed the specification's decisions:\n%s", i, g)
		}
	}
	if !slices.ContainsFunc(goals, func(g string) bool {
		return strings.Contains(g, "Write the tests first") && strings.Contains(g, "shout_test.go calls Shout")
	}) {
		t.Error("the tests were not handed the test strategy")
	}
}

// A unit that finds its work done by the unit before it changes
// nothing, and the change lands all the same.
func TestAUnitWithNothingLeftToDo(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	est := estate.NewLocal()
	twoUnits := `{"approach":{"summary":"Shout, then check.","steps":["test","shout","check"],"risks":["none"]},
"units":[
 {"title":"Shout","scope":["shout_test.go","greet.go"],"criteria":["CR-001-01"],"objective":"Shout.","tasks":["Test Shout.","Add Shout."],"done_when":["builds"]},
 {"title":"the suite","scope":["greet.go"],"criteria":["CR-001-01","CR-001-02"],"objective":"Pass the suite.","tasks":["Mend what fails."],"done_when":["the suite passes"]}]}`
	files := map[string]string{
		"shout_test.go": "package greet\n\nimport \"testing\"\n\nfunc TestShout(t *testing.T) {\n\tif Shout(\"a\") != \"HELLO, A\" {\n\t\tt.Fatal()\n\t}\n}\n",
		"greet.go":      "package greet\n\nimport \"strings\"\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n\nfunc Shout(n string) string { return strings.ToUpper(Greet(n)) }\n",
	}
	cfg := Config{Model: planned{stubModel{answer: spec}, twoUnits}, Executor: stubExecutor{files: files}, Estate: est, Gate: gate.New(est), Person: "a test"}
	var run *Run
	run = New(cfg, repo, "make it possible to shout the greeting", func() {
		if run.View().Question != "" {
			go run.Accept()
		}
	})
	if err := run.Start(context.Background()); err != nil {
		c, _ := artifact.Load(run.View().Dir)
		t.Fatalf("%v: %v", err, cfg.Gate.Check(context.Background(), c).Problems())
	}
}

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
	if p := c.Meta.Plan; p == nil || len(p.Units) != 1 {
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

// testsFirst is an agent that writes its tests and their ledger first and
// says so, mending them once if told to, then writes the code.
type testsFirst struct {
	stubExecutor
	answers *[]string
}

func (e testsFirst) Run(ctx context.Context, t harness.Task, emit func(harness.Event)) (harness.Result, error) {
	if t.HoldTests != nil {
		for _, p := range t.Scope {
			if strings.HasSuffix(p, "_test.go") {
				if err := os.WriteFile(filepath.Join(t.Workspace, p), []byte(e.files[p]), 0o644); err != nil {
					return harness.Result{Terminal: harness.FailedTask}, err
				}
			}
		}
		writeLedger(t)
		for range 2 {
			h := t.HoldTests(ctx)
			*e.answers = append(*e.answers, h.Why)
			if h.Stand || h.Already {
				break
			}
		}
	}
	return e.stubExecutor.Run(ctx, t, emit)
}

// Tests are held to their criteria as soon as they are written, before
// the code: what the reviewer finds goes to the agent writing them, which
// mends them there, and assurance takes them as they were held rather than
// sending the whole change back through execution.
func TestTestsAreHeldWhereTheyAreWritten(t *testing.T) {
	t.Parallel()
	est := estate.NewLocal()
	var goals, answers []string
	asked := &atomic.Int32{}
	cfg := Config{Model: testsBlocked{stubModel{answer: spec}, asked}, Executor: testsFirst{stubExecutor{goals: &goals, files: shoutFiles}, &answers},
		Estate: est, Gate: gate.New(est), Person: "a test", One: true}
	run, _, err := carry(t, cfg)
	if err != nil {
		t.Fatalf("the task stopped: %v", err)
	}
	if len(answers) != 2 || !strings.Contains(answers[0], "an empty name is not judged") || answers[1] != "" {
		for _, s := range run.View().Steps {
			t.Logf("%d %s", s.Area, s.Text)
		}
		t.Errorf("the agent was not told what to mend, then that its tests stand: %q", answers)
	}
	if n := asked.Load(); n != 2 {
		t.Errorf("the tests were reviewed %d times, want twice as they were written and not again", n)
	}
	if len(goals) != 1 {
		t.Errorf("the change went through execution %d times", len(goals))
	}
	if !strings.Contains(goals[0], "tests_written") || !strings.Contains(goals[0], "fitted to the code") {
		t.Errorf("the agent was not told beforehand how its tests are held: %q", goals[0])
	}
	if b, _ := os.ReadFile(filepath.Join(run.View().Dir, "05-assurance.md")); !strings.Contains(string(b), "before the code") {
		t.Errorf("assurance does not say the tests were held as they were written:\n%s", b)
	}
}

// A change too large for one agent is handed to the planner to divide.
func TestAChangeTooLargeForOneAgentIsDivided(t *testing.T) {
	t.Parallel()
	est := estate.NewLocal()
	var goals []string
	cfg := Config{Model: stubModel{answer: spec}, Executor: stubExecutor{goals: &goals, files: map[string]string{
		"shout_test.go": shoutFiles["shout_test.go"],
		"greet.go":      shoutFiles["greet.go"],
	}}, Estate: est, Gate: gate.New(est), Person: "a test", One: true}
	cfg.Bounds.Flow.OneLines = 1
	run, _, err := carry(t, cfg)
	if err != nil {
		t.Fatalf("the task stopped: %v", err)
	}
	c, _ := artifact.Load(run.View().Dir)
	if p := c.Meta.Plan; p == nil || p.Planner == oneAgent {
		t.Errorf("a change too large for one agent was not handed to the planner: %+v", p)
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

// askingFirst writes its tests, has them held, and keeps what the check
// runs before the rest: at its start, and once its tests are written.
type askingFirst struct {
	stubExecutor
	before, after *[]string
}

func (a askingFirst) Run(ctx context.Context, t harness.Task, emit func(harness.Event)) (harness.Result, error) {
	*a.before = t.First()
	res, err := a.stubExecutor.Run(ctx, t, emit)
	if t.HoldTests != nil {
		t.HoldTests(ctx)
	}
	*a.after = t.First()
	return res, err
}

// The tests a unit writes run before the packages it touches, though none
// was written when it began: what fails in them is said in seconds, not
// after the estate's own tests.
func TestTheTestsAUnitWritesAreCheckedFirst(t *testing.T) {
	t.Parallel()
	est := estate.NewLocal()
	var before, after []string
	cfg := Config{Model: stubModel{answer: spec}, Executor: askingFirst{stubExecutor{files: shoutFiles}, &before, &after},
		Estate: est, Gate: gate.New(est), Person: "a test", One: true}
	if _, _, err := carry(t, cfg); err != nil {
		t.Fatalf("the task stopped: %v", err)
	}
	if len(before) != 0 || !strings.Contains(strings.Join(after, " "), "TestShout") {
		t.Errorf("run first: %q at its start, %q once its tests are written", before, after)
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

// leftEarlier is an agent whose tests, before it mended them, wrote a file
// where they ran; as they stand they write none.
type leftEarlier struct{ stubExecutor }

func (l leftEarlier) Run(ctx context.Context, t harness.Task, emit func(harness.Event)) (harness.Result, error) {
	res, err := l.stubExecutor.Run(ctx, t, emit)
	_ = os.WriteFile(filepath.Join(t.Workspace, "leftover.txt"), []byte("x"), 0o644)
	return res, err
}

// A file left by the tests as they were before they were mended is no edit
// of the agent's: where the check passes without it, it is taken away and
// the finished work is kept.
func TestWhatMendedTestsOnceLeftIsTakenAway(t *testing.T) {
	t.Parallel()
	est := estate.NewLocal()
	var goals []string
	cfg := Config{Model: stubModel{answer: spec}, Executor: leftEarlier{stubExecutor{goals: &goals, files: shoutFiles}},
		Estate: est, Gate: gate.New(est), Person: "a test", One: true}
	_, repo, err := carry(t, cfg)
	if err != nil {
		t.Fatalf("the task stopped: %v", err)
	}
	if len(goals) != 1 {
		t.Errorf("the work was carried %d times", len(goals))
	}
	if _, err := os.Stat(filepath.Join(repo, "leftover.txt")); err == nil {
		t.Error("what an earlier run left landed")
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

// testsHollow is a model whose reviewer of the tests fills its form in
// with nothing: always, or the first time only.
type testsHollow struct {
	stubModel
	always bool
	asked  *atomic.Int32
}

func (m testsHollow) Ask(ctx context.Context, system, prompt string) (string, llm.Usage, error) {
	if system == testsReviewSystem && (m.asked.Add(1) == 1 || m.always) {
		return `{"verdict":"insufficient","findings":[{"severity":"blocking","where":"placeholder","finding":"placeholder","suggestion":"placeholder"}],"questions_for_the_person":[]}`, llm.Usage{Model: "stub"}, nil
	}
	return m.stubModel.Ask(ctx, system, prompt)
}

// A review whose finding says nothing is asked for again, and stops no
// work: its author could not mend it.
func TestAnEmptyFindingStopsNothing(t *testing.T) {
	t.Parallel()
	for _, always := range []bool{false, true} {
		est := estate.NewLocal()
		var goals []string
		asked := &atomic.Int32{}
		cfg := Config{Model: testsHollow{stubModel{answer: spec}, always, asked}, Executor: stubExecutor{goals: &goals, files: shoutFiles},
			Estate: est, Gate: gate.New(est), Person: "a test", One: true}
		if _, _, err := carry(t, cfg); err != nil {
			t.Fatalf("always %v: the task stopped: %v", always, err)
		}
		if len(goals) != 1 || asked.Load() != 2 {
			t.Errorf("always %v: the work was carried %d times, the review asked %d times", always, len(goals), asked.Load())
		}
	}
}

// Tests that pass and are still found not to judge the criteria, mended
// as often as a change is carried again, are the person's to settle, asked
// with what the reviewer found: held by them, the change lands on them;
// sent back, it stops saying why, not as a criterion that failed.
func TestTestsNeverFoundSoundAreThePersonsToSettle(t *testing.T) {
	t.Parallel()
	for _, held := range []bool{true, false} {
		est := estate.NewLocal()
		cfg := Config{Model: testsNeverSound{stubModel{answer: spec}}, Executor: stubExecutor{files: shoutFiles},
			Estate: est, Gate: gate.New(est), Person: "a test", One: true}
		var run *Run
		asked := 0
		run = New(cfg, estateFixture(t), "make it possible to shout the greeting", func() {
			v := run.View()
			if v.Question == "" {
				return
			}
			if strings.Contains(v.Question, "still finds them not judging the criteria") {
				asked++
				if !strings.Contains(v.Question, "an empty name is not judged") {
					t.Errorf("the person is not told what the reviewer found: %s", v.Question)
				}
				if !held {
					go run.Refuse("an empty name matters", nil)
					return
				}
			}
			go run.Accept()
		})
		err := run.Start(context.Background())
		if asked != 1 {
			t.Fatalf("held %v: the person was asked to settle the tests %d times, want 1", held, asked)
		}
		if held {
			if err != nil {
				t.Fatalf("the change held by the person stopped: %v", err)
			}
			c, _ := artifact.Load(run.View().Dir)
			if rep := cfg.Gate.Check(context.Background(), c); !rep.Passed() {
				t.Errorf("it does not pass the gate: %v", rep.Problems())
			}
			continue
		}
		if err == nil {
			t.Fatal("the change landed on tests the person sent back")
		}
		steps := run.View().Steps
		if last := steps[len(steps)-1].Text; !strings.Contains(last, "the tests pass, but") || !strings.Contains(last, "an empty name matters") {
			t.Errorf("it stopped saying %q", last)
		}
	}
}

// Every unit's agent, which writes its tests, is told how a test reaches
// the state it judges, in the planner's own words.
func TestAUnitIsToldHowATestReachesItsState(t *testing.T) {
	r := &Run{dir: t.TempDir()}
	if !strings.Contains(r.goal(unit{id: "WU-001-01", title: "shout"}), testSetup) {
		t.Error("a unit is not told how a test reaches its state")
	}
	if !strings.Contains(plannerSystem, testSetup) {
		t.Error("the planner lost the rule")
	}
}
