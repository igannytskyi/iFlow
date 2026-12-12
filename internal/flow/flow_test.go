package flow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/igannytskyi/iflow/internal/agent/harness"
	"github.com/igannytskyi/iflow/internal/agent/llm"
	"github.com/igannytskyi/iflow/internal/console"
	"github.com/igannytskyi/iflow/internal/estate"
	"github.com/igannytskyi/iflow/internal/language"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/method/gate"
	"github.com/igannytskyi/iflow/internal/method/meta"
)

// stubModel answers area 1 with a fixed specification, and keeps what it
// was handed where asked to.
type stubModel struct {
	answer string
	handed *[]string
}

func (s stubModel) Name() string { return "stub" }
func (s stubModel) Ask(_ context.Context, system, prompt string) (string, llm.Usage, error) {
	if s.handed != nil {
		*s.handed = append(*s.handed, prompt)
	}
	switch system {
	case plannerSystem:
		return plan, llm.Usage{Model: "stub", Input: 80, Output: 40}, nil
	case specReviewSystem:
		// The first review sends the specification back; the second finds
		// nothing that stops the work.
		if !strings.Contains(prompt, "What a reviewer found") && s.handed != nil && countReviews(*s.handed) == 1 {
			return `{"verdict":"insufficient","findings":[{"severity":"blocking","where":"Edge cases","finding":"an empty name is not covered","suggestion":"say what shouting nothing gives"},{"severity":"major","where":"Risks","finding":"the risks are thin","suggestion":""}],"questions_for_the_person":["should shouting add an exclamation mark?"]}`, llm.Usage{Model: "stub"}, nil
		}
		return `{"verdict":"sufficient","findings":[{"severity":"minor","where":"Risks","finding":"thin","suggestion":""}],"questions_for_the_person":[]}`, llm.Usage{Model: "stub"}, nil
	case planReviewSystem, testsReviewSystem:
		return `{"verdict":"sufficient","findings":[],"questions_for_the_person":[]}`, llm.Usage{Model: "stub"}, nil
	}
	return s.answer, llm.Usage{Model: "stub", Input: 100, Output: 50}, nil
}

// countReviews is how many reviews of a specification were asked for.
func countReviews(prompts []string) int {
	n := 0
	for _, p := range prompts {
		if strings.HasPrefix(p, "# The specification") && !strings.Contains(p, "# The plan") && !strings.Contains(p, "# What the units may touch") {
			n++
		}
	}
	return n
}

// plan is what the planner answers: one unit, writing the test and the
// change.
const plan = `{"approach":{"summary":"Add Shout beside Greet.","steps":["write the test","add Shout"],"risks":["none"]},
"units":[
 {"title":"Shout","scope":["shout_test.go","greet.go"],"criteria":["CR-001-01","CR-001-02"],"requirements":["FR-1"],"objective":"Shout greets in capitals.","tasks":["Test that Shout(\"a\") is HELLO, A.","Add func Shout(n string) string returning Greet(n) in capitals."],"constraints":["leave Greet as it is"],"done_when":["the suite passes"]}]}`

// humanPlan is plan with the criterion only a person sees given, as every
// criterion is, to the code unit that makes it true.
var humanPlan = strings.Replace(plan, `"criteria":["CR-001-01","CR-001-02"]`, `"criteria":["CR-001-01","CR-001-02","CR-001-03"]`, 1)

// stubExecutor writes what each unit's scope asks for, and keeps the pack each unit was handed where asked to.
type stubExecutor struct {
	files  map[string]string
	packs  *[]string
	goals  *[]string
	checks *[]string // each unit's check, as it was handed
	// meanwhile, where set, is written into the estate itself while a code
	// unit runs: another change landing on the same ground.
	meanwhile func()
	// judged, where set, gets how each code unit's judge held its check as
	// it ran once the unit's files were written.
	judged *[]bool
}

func (s stubExecutor) Name() string    { return "stub" }
func (s stubExecutor) Version() string { return "1" }
func (s stubExecutor) Run(_ context.Context, t harness.Task, emit func(harness.Event)) (harness.Result, error) {
	if s.packs != nil {
		*s.packs = append(*s.packs, t.Context)
	}
	if s.goals != nil {
		*s.goals = append(*s.goals, t.Goal)
	}
	if s.checks != nil {
		*s.checks = append(*s.checks, strings.Join(t.Check, " "))
	}
	if s.meanwhile != nil && writesCode(t) {
		s.meanwhile()
	}
	for _, p := range t.Scope {
		if p == LedgerFile {
			continue // written last, of what was written
		}
		emit(harness.Event{At: time.Now(), Kind: harness.Called, Tool: "write_file", Detail: p})
		if err := os.WriteFile(filepath.Join(t.Workspace, p), []byte(s.files[p]), 0o644); err != nil {
			return harness.Result{Terminal: harness.FailedTask}, err
		}
	}
	if slices.Contains(t.Scope, LedgerFile) {
		writeLedger(t)
	}
	if s.judged != nil && t.Judge != nil && len(t.Check) > 0 && writesCode(t) {
		c := exec.Command(t.Check[0], t.Check[1:]...)
		c.Dir = t.Workspace
		out, err := c.CombinedOutput()
		ok, _ := t.Judge(err == nil, string(out))
		*s.judged = append(*s.judged, ok)
	}
	return harness.Result{Terminal: harness.Candidate, Summary: "wrote " + strings.Join(t.Scope, ", "), Steps: len(t.Scope)}, nil
}

// writesCode says whether a task may write a file that is not a test.
func writesCode(t harness.Task) bool {
	return slices.ContainsFunc(t.Scope, func(p string) bool { return p != LedgerFile && !strings.HasSuffix(p, "_test.go") })
}

// writeLedger states, as a unit's agent would, which criterion each
// test it wrote judges: the criteria its goal names, in turn.
func writeLedger(t harness.Task) {
	_, rest, _ := strings.Cut(t.Goal, "The criteria are ")
	list, _, _ := strings.Cut(rest, ";")
	crit := strings.Split(list, ", ")
	var entries []ledgerEntry
	for _, p := range t.Scope {
		src, err := os.ReadFile(filepath.Join(t.Workspace, p))
		if p == LedgerFile || err != nil {
			continue
		}
		for _, name := range language.TestsDeclared(p, src) {
			entries = append(entries, ledgerEntry{Test: name, File: p, Criterion: crit[len(entries)%len(crit)]})
		}
	}
	b, _ := json.Marshal(entries)
	_ = os.WriteFile(filepath.Join(t.Workspace, LedgerFile), b, 0o644)
}

const spec = `{"slug":"shout","name":"shout","statement":"The greeting can be shouted.","class":"C3","prose":"A shouted greeting is in capitals.",
"document":{"summary":"A greeting can be shouted.","context":"Greetings are only spoken.","goals":["shout"],"non_goals":["whisper"],"users":["a caller"],"user_stories":["As a caller, I want to shout a greeting, so that it is heard."],"flows":["Shouting a name greets it in capitals."],"requirements":["A shouted greeting is the greeting in capitals."],"interfaces":["func Shout(n string) string"],"components":["greet.go holds Shout beside Greet."],"edge_cases":["an empty name shouts HELLO, "],"risks":["none"],"open_questions":[],"test_strategy":["shout_test.go calls Shout"]},
"criteria":[
 {"criterion":"A shouted greeting is in capitals","when":"a greeting is shouted","then":"every letter is a capital","plan":"required","threshold":"exact text","judged_by_new_tests":true,"through":"Shout","example":"given the name a, Shout returns HELLO, A"},
 {"criterion":"Nothing else in the estate moves.","when":"the whole suite is run","then":"it stands as before","plan":"not-required","threshold":"identical","judged_by_new_tests":false}],
"scope":["greet.go"],"new_tests":["shout_test.go"],"existing_tests":["greet_test.go"],
"termination":[{"condition":"shouting needs a new dependency","action":"stop"}]}`

func estateFixture(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go toolchain to judge the fixture with")
	}
	dir := t.TempDir()
	files := map[string]string{
		"go.mod":        "module example.com/greet\n\ngo 1.22\n",
		"greet.go":      "package greet\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n",
		"greet_test.go": "package greet\n\nimport \"testing\"\n\nfunc TestGreet(t *testing.T) {\n\tif Greet(\"a\") != \"Hello, a\" {\n\t\tt.Fatal()\n\t}\n}\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestATaskTravelsThePath(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	est := estate.NewLocal()
	var prompts, packs, goals []string
	var landed string
	cfg := Config{
		Model: stubModel{spec, &prompts},
		Executor: stubExecutor{packs: &packs, goals: &goals, files: map[string]string{
			"shout_test.go": "package greet\n\nimport \"testing\"\n\nfunc TestShout(t *testing.T) {\n\tif Shout(\"a\") != \"HELLO, A\" {\n\t\tt.Fatal()\n\t}\n}\n",
			"greet.go":      "package greet\n\nimport \"strings\"\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n\nfunc Shout(n string) string { return strings.ToUpper(Greet(n)) }\n",
		}},
		Estate: est, Gate: gate.New(est), Person: "a test",
	}
	defer func() {
		// One unit writes the tests and the code, from its brief.
		if len(goals) != 1 || !strings.Contains(goals[0], "Add func Shout") {
			t.Errorf("the units were not handed their briefs: %q", goals)
		}
		if b, _ := os.ReadFile(filepath.Join(landed, "plan.md")); !strings.Contains(string(b), "## The units") || !strings.Contains(string(b), "Planned by stub") {
			t.Errorf("the plan does not describe its units:\n%s", b)
		}
		if b, _ := os.ReadFile(filepath.Join(landed, "units", "WU-001-01.md")); !strings.Contains(string(b), "Add func Shout") {
			t.Errorf("the unit's ticket is not kept:\n%s", b)
		}
		// Each agent is handed the least it needs: the model stating the
		// intent sees what the estate defines, never its code; the agent
		// carrying the unit sees the code it changes.
		if len(prompts) == 0 || !strings.Contains(prompts[0], "greet.go: Greet") || strings.Contains(prompts[0], `"Hello, "`) {
			t.Errorf("the intent was handed the wrong view of the estate:\n%s", prompts)
		}
		// The author is asked, a reviewer sends the specification back, the
		// author writes it again with what was found, a second review lets it
		// through; then the planner, and a reviewer of the plan.
		var planner, redraft string
		for _, p := range prompts {
			if strings.Contains(p, "# What the units may touch") {
				planner = p
			}
			if strings.Contains(p, "What a reviewer found stops the work") && strings.Contains(p, "an empty name is not covered") && strings.HasPrefix(p, "The task") {
				redraft = p
			}
		}
		// It mends its own specification where the blocking finding
		// stands, handed nothing that does not stop the work.
		if redraft == "" {
			t.Error("the author was never handed what the reviewer found")
		} else if !strings.Contains(redraft, "# Your specification\n\n```json") || !strings.Contains(redraft, "Mend it at exactly these places") || strings.Contains(redraft, "the risks are thin") {
			t.Errorf("the author was not asked to mend its specification at the blocking finding alone:\n%s", redraft)
		}
		if !strings.Contains(planner, "## How a person uses it") || !strings.Contains(planner, "FR-1 ") || strings.Contains(planner, `"Hello, "`) {
			t.Errorf("the planner was not handed the specification as a document, and no code:\n%s", planner)
		}
		// One round of review: the specification and the plan reviewed once.
		for _, f := range []string{"specification-1.md", "plan-1.md"} {
			if _, err := os.Stat(filepath.Join(landed, "reviews", f)); err != nil {
				t.Errorf("review %s was not kept", f)
			}
		}
		if len(packs) != 1 {
			t.Fatalf("%d packs handed", len(packs))
		}
		for _, w := range []string{"May change:", "shout_test.go", "func Greet(n string) string"} {
			if !strings.Contains(packs[0], w) {
				t.Errorf("the unit was not handed %q:\n%s", w, packs[0])
			}
		}
	}()
	var mu sync.Mutex
	asked := 0
	var run *Run
	run = New(cfg, repo, "make it possible to shout the greeting", func() {
		if v := run.View(); v.Question != "" {
			mu.Lock()
			asked++
			mu.Unlock()
			go run.Accept()
		}
	})
	run.Settles("earlier#1")
	if err := run.Start(context.Background()); err != nil {
		for _, s := range run.View().Steps {
			t.Logf("%d %s", s.Area, s.Text)
		}
		t.Fatalf("the task stopped: %v", err)
	}
	v := run.View()
	landed = v.Dir
	for n := 1; n <= 6; n++ {
		if v.Areas[n] != Done {
			t.Errorf("area %d ended %s", n, v.Areas[n])
		}
	}
	if asked == 0 {
		t.Error("the person was never asked to accept the criteria")
	}
	c, err := artifact.Load(v.Dir)
	if err == nil {
		if e := c.Meta.Execution; e == nil || len(e.Tests) != 1 || e.Tests[0] != (meta.TestRecord{Test: "TestShout", File: "shout_test.go", Criterion: "CR-001-01", Unit: "WU-001-01"}) {
			t.Errorf("the execution does not keep the test ledger: %+v", e)
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	// Every document the run wrote is in the data model: JSON beside its
	// Markdown, read back whole and breaking nothing of the model.
	for _, st := range artifact.Stages {
		if _, err := os.Stat(artifact.JSONFile(v.Dir, st)); err != nil {
			t.Errorf("%s was not written in the data model: %v", st, err)
		}
	}
	if len(c.Meta.Problems) > 0 || c.Meta.Landing == nil || len(c.Meta.Record) == 0 || c.Meta.Specification.Criteria[0].ID != "CR-001-01" {
		t.Errorf("the change does not read back in the model: %v", c.Meta.Problems)
	}
	for _, d := range []any{c.Meta.Intent, c.Meta.Specification, c.Meta.Plan, c.Meta.Admission, c.Meta.Execution, c.Meta.Assurance, c.Meta.Landing} {
		if ps := meta.Validate(d); len(ps) > 0 {
			t.Errorf("a document breaks the model: %v", ps)
		}
	}
	rep := cfg.Gate.Check(context.Background(), c)
	if !rep.Passed() {
		t.Errorf("the landed change does not pass the gate: %v", rep.Problems())
	}
	if b, _ := os.ReadFile(filepath.Join(repo, "greet.go")); !strings.Contains(string(b), "Shout") {
		t.Error("the repair did not enter the estate")
	}
	if b, _ := os.ReadFile(filepath.Join(v.Dir, "candidates", "CA-001-01", "failing-before.txt")); !strings.Contains(string(b), "FAIL") {
		t.Errorf("the reproduction was not shown to fail before the change: %s", b)
	}
	// What the unit's agent did and what the commands the run started said
	// are in the change's console, by who: the unit, and each area.
	if b, _ := os.ReadFile(filepath.Join(v.Dir, artifact.ConsoleDir, "WU-001-01"+console.Ext)); !strings.Contains(string(b), "› write_file greet.go") || !strings.Contains(string(b), "$ ") {
		t.Errorf("the unit's console does not say what its agent did and its checks said:\n%s", b)
	}
	if b, _ := os.ReadFile(filepath.Join(v.Dir, artifact.ConsoleDir, "5 assurance"+console.Ext)); !strings.Contains(string(b), "$ ") || !strings.Contains(string(b), "— passed in") {
		t.Errorf("the assurance's console does not say what its commands said:\n%s", b)
	}
	if b, _ := os.ReadFile(filepath.Join(v.Dir, "05-assurance.md")); !strings.Contains(string(b), "| earlier#1 | this change |") {
		t.Errorf("the escalation the task was started to close is not recorded closed:\n%s", b)
	}
	// The estate's own runner, run where a person runs it, sees the estate
	// and not the copies of candidates its change folders keep.
	cmd := exec.Command("go", "test", "-count=1", "./...")
	cmd.Dir = repo
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("the estate's own tests fail after the landing:\n%s", out)
	}
}

func TestARefusalStopsThePath(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	est := estate.NewLocal()
	cfg := Config{Model: stubModel{answer: spec}, Executor: stubExecutor{}, Estate: est, Gate: gate.New(est), Person: "a test"}
	var run *Run
	run = New(cfg, repo, "make it possible to shout", func() {
		if v := run.View(); v.Question != "" {
			go run.Refuse("not what I meant", nil)
		}
	})
	if err := run.Start(context.Background()); err == nil {
		t.Fatal("a refused specification went on")
	}
	v := run.View()
	if v.Areas[1] != Failed || v.Areas[2] != Idle {
		t.Errorf("areas after refusal: %v", v.Areas)
	}
	if b, _ := os.ReadFile(filepath.Join(v.Dir, "record.md")); !strings.Contains(string(b), "not what I meant") {
		t.Error("the refusal's ground was not recorded")
	}
}

func TestASlugNothingSurvivesOf(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	est := estate.NewLocal()
	unsluggable := strings.Replace(spec, `"slug":"shout"`, `"slug":"★☆★"`, 1)
	cfg := Config{Model: stubModel{answer: unsluggable}, Executor: stubExecutor{}, Estate: est, Gate: gate.New(est), Person: "a test"}
	var run *Run
	run = New(cfg, repo, "shout", func() {
		if v := run.View(); v.Question != "" {
			go run.Refuse("only the folder is under test", nil)
		}
	})
	_ = run.Start(context.Background())
	want := filepath.Join(repo, "changes", "change-001")
	if got := run.View().Dir; got != want {
		t.Fatalf("change folder = %q, want %q", got, want)
	}
	if _, err := os.Stat(filepath.Join(want, "00-intent.md")); err != nil {
		t.Error("the intent is not in the change's folder")
	}
}

// Runs started side by side each take a number of their own.
func TestNumbersAreTakenOnce(t *testing.T) {
	t.Parallel()
	repo := t.TempDir()
	got := make(chan int, 20)
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() { got <- nextNumber(repo) })
	}
	wg.Wait()
	close(got)
	seen := map[int]bool{}
	for n := range got {
		if seen[n] {
			t.Fatalf("number %d was taken twice", n)
		}
		seen[n] = true
	}
}

// failing fails the code unit once, as a process ending would leave it.
type failing struct {
	stubExecutor
	fail *bool
}

func (f failing) Run(ctx context.Context, t harness.Task, emit func(harness.Event)) (harness.Result, error) {
	if *f.fail && writesCode(t) {
		*f.fail = false
		return harness.Result{Terminal: harness.FailedSubstrate, Summary: "the process ended"}, nil
	}
	return f.stubExecutor.Run(ctx, t, emit)
}

// saysCannot says, the first time it is handed the code unit, that it cannot
// be done as planned.
type saysCannot struct {
	stubExecutor
	said *bool
}

func (s saysCannot) Run(ctx context.Context, t harness.Task, emit func(harness.Event)) (harness.Result, error) {
	if !*s.said && writesCode(t) {
		*s.said = true
		return harness.Result{Terminal: harness.FailedTask, Summary: "the helper Shoutify it relies on does not exist", Cannot: "the helper Shoutify it relies on does not exist"}, nil
	}
	return s.stubExecutor.Run(ctx, t, emit)
}

// saysOutside says, the first time it is handed the code unit, that it
// cannot be done unless a file outside the specification's scope changes.
type saysOutside struct {
	stubExecutor
	said *bool
}

func (s saysOutside) Run(ctx context.Context, t harness.Task, emit func(harness.Event)) (harness.Result, error) {
	if !*s.said && writesCode(t) {
		*s.said = true
		why := "the shout must be bound in main.go, outside my scope"
		return harness.Result{Terminal: harness.FailedTask, Summary: why, Cannot: why, Blames: []string{"main.go", "greet.go"}}, nil
	}
	return s.stubExecutor.Run(ctx, t, emit)
}

// stoppedAtPlanning stops the run when the planner is asked, the way a
// person's stop lands while the planner works.
type stoppedAtPlanning struct {
	stubModel
	stop context.CancelFunc
}

func (s stoppedAtPlanning) Ask(ctx context.Context, system, prompt string) (string, llm.Usage, error) {
	if system == plannerSystem {
		s.stop()
		return "", llm.Usage{}, ctx.Err()
	}
	return s.stubModel.Ask(ctx, system, prompt)
}

// A run stopped while its plan is asked for stops: no plan is made in the
// planner's place, and nothing is admitted on one.
func TestARunStoppedWhilePlanningStops(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	est := estate.NewLocal()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cfg := Config{Model: stoppedAtPlanning{stubModel{answer: spec}, cancel}, Executor: stubExecutor{}, Estate: est, Gate: gate.New(est), Person: "a test"}
	var run *Run
	run = New(cfg, repo, "make it possible to shout the greeting", func() {
		if run.View().Question != "" {
			go run.Accept()
		}
	})
	if err := run.Start(ctx); err == nil {
		t.Fatal("a run stopped while planning went on")
	}
	c, _ := artifact.Load(run.View().Dir)
	if c.Meta.Plan != nil || c.Meta.Admission != nil {
		t.Error("a plan was made in the planner's place, though the run was stopped")
	}
	// Nothing is shown at work once it stopped: the area it stopped in
	// says so.
	if a := run.View().Areas; a[2] != Failed || slices.Contains(a[:], Working) {
		t.Errorf("a stopped run's areas stand as %v", a)
	}
	// And its record keeps where: a screen opened later marks the same
	// area.
	if again, _ := artifact.Load(run.View().Dir); again.StoppedIn() != 2 {
		t.Errorf("StoppedIn() = %d, want 2, the area the run was stopped in", again.StoppedIn())
	}
}

// A configuration that leaves out the estate and the gate carries a task
// all the same, on the estate on disk and the gate over it.
func TestAConfigWithoutEstateOrGateWorks(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	cfg := Config{Model: stubModel{answer: spec}, Executor: stubExecutor{files: map[string]string{
		"shout_test.go": "package greet\n\nimport \"testing\"\n\nfunc TestShout(t *testing.T) {\n\tif Shout(\"a\") != \"HELLO, A\" {\n\t\tt.Fatal()\n\t}\n}\n",
		"greet.go":      "package greet\n\nimport \"strings\"\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n\nfunc Shout(n string) string { return strings.ToUpper(Greet(n)) }\n",
	}}, Person: "a test"}
	var run *Run
	run = New(cfg, repo, "make it possible to shout the greeting", func() {
		if run.View().Question != "" {
			go run.Accept()
		}
	})
	if err := run.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// planned answers the planner with a plan of its own.
type planned struct {
	stubModel
	plan string
}

func (s planned) Ask(ctx context.Context, system, prompt string) (string, llm.Usage, error) {
	if system == plannerSystem {
		if s.handed != nil {
			*s.handed = append(*s.handed, prompt)
		}
		return s.plan, llm.Usage{Model: "stub"}, nil
	}
	return s.stubModel.Ask(ctx, system, prompt)
}

// widePlanner plans, the first time it is asked, a code unit that writes a
// file outside the specification's scope — what it found the change must
// touch — and the plan as written after that.
type widePlanner struct {
	stubModel
	asked *int
}

func (w widePlanner) Ask(ctx context.Context, system, prompt string) (string, llm.Usage, error) {
	if system == plannerSystem {
		*w.asked++
		if *w.asked == 1 {
			return strings.Replace(plan, `"scope":["shout_test.go","greet.go"]`, `"scope":["shout_test.go","greet.go","main.go"]`, 1), llm.Usage{Model: "stub"}, nil
		}
	}
	return w.stubModel.Ask(ctx, system, prompt)
}

// A run whose context a keeping service ended says it was kept, not a bare
// "context canceled"; one ended without a cause says what it said.
func TestARunStoppedByItsKeeperSaysItIsKept(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancelCause(context.Background())
	inner, stop := context.WithCancel(ctx)
	defer stop()
	cancel(ErrKept)
	if err := stopCause(inner, fmt.Errorf("area 4: %w", inner.Err())); !errors.Is(err, ErrKept) {
		t.Errorf("stopped with %v", err)
	}
	plain, end := context.WithCancel(context.Background())
	end()
	if err := stopCause(plain, plain.Err()); !errors.Is(err, context.Canceled) {
		t.Errorf("stopped with %v", err)
	}
}

// A run that stops on failing checks keeps what they said beside the
// change; a stop on anything else leaves none of an earlier one.
func TestAStopOnChecksKeepsWhatTheySaid(t *testing.T) {
	t.Parallel()
	r := &Run{dir: t.TempDir(), slug: "x"}
	r.failing("$ go test ./...\n--- FAIL: TestShout")
	if err := r.recordStop(4, "stopped in area 4: its tests still fail"); err != nil {
		t.Fatal(err)
	}
	if got := artifact.Checks(r.dir); got != "$ go test ./...\n--- FAIL: TestShout" {
		t.Fatalf("kept %q", got)
	}
	again := &Run{dir: r.dir, slug: "x"}
	if err := again.recordStop(2, "stopped in area 2: the planner failed"); err != nil {
		t.Fatal(err)
	}
	if got := artifact.Checks(r.dir); got != "" {
		t.Errorf("a stop on no checks kept %q", got)
	}
}
