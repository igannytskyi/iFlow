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
	"github.com/igannytskyi/iflow/internal/estate"
	"github.com/igannytskyi/iflow/internal/estate/reader"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/method/gate"
	"github.com/igannytskyi/iflow/internal/method/meta"
	"github.com/igannytskyi/iflow/internal/tuning"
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
		for _, name := range declaredTests(p, src) {
			entries = append(entries, ledgerEntry{Test: name, File: p, Criterion: crit[len(entries)%len(crit)]})
		}
	}
	b, _ := json.Marshal(entries)
	_ = os.WriteFile(filepath.Join(t.Workspace, LedgerFile), b, 0o644)
}

const spec = `{"slug":"shout","name":"shout","statement":"The greeting can be shouted.","class":"C3","prose":"A shouted greeting is in capitals.",
"document":{"summary":"A greeting can be shouted.","context":"Greetings are only spoken.","goals":["shout"],"non_goals":["whisper"],"users":["a caller"],"user_stories":["As a caller, I want to shout a greeting, so that it is heard."],"flows":["Shouting a name greets it in capitals."],"requirements":["A shouted greeting is the greeting in capitals."],"interfaces":["func Shout(n string) string"],"components":["greet.go holds Shout beside Greet."],"edge_cases":["an empty name shouts HELLO, "],"risks":["none"],"open_questions":[],"test_strategy":["shout_test.go calls Shout"]},
"criteria":[
 {"criterion":"A shouted greeting is in capitals","when":"a greeting is shouted","then":"every letter is a capital","plan":"required","threshold":"exact text","judged_by_new_tests":true},
 {"criterion":"Nothing else moves","when":"the whole suite is run","then":"it stands as before","plan":"not-required","threshold":"identical","judged_by_new_tests":false}],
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
	cyrillic := strings.Replace(spec, `"slug":"shout"`, `"slug":"страницы-каталога"`, 1)
	cfg := Config{Model: stubModel{answer: cyrillic}, Executor: stubExecutor{}, Estate: est, Gate: gate.New(est), Person: "a test"}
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

// A specification sent back is written again from the person's notes, and
// the person is asked again; the second time they accept it and the path
// goes on.
func TestSendingBackRewritesTheSpecification(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	est := estate.NewLocal()
	var prompts []string
	cfg := Config{Model: stubModel{answer: spec, handed: &prompts}, Executor: stubExecutor{}, Estate: est, Gate: gate.New(est), Person: "a test"}
	// Each question is answered once: what changed is said more than once
	// while one waits, and a second answer to it would be lost or taken for
	// the next.
	var mu sync.Mutex
	asked := 0
	var run *Run
	run = New(cfg, repo, "make it possible to shout", func() {
		v := run.View()
		mu.Lock()
		defer mu.Unlock()
		if v.Question == "" || v.Asked <= asked {
			return
		}
		asked = v.Asked
		ground := "stop here" // the second answer only proves it was asked again
		if asked == 1 {
			ground = "an empty name should shout HELLO, WORLD"
		}
		go run.Refuse(ground, nil)
	})
	_ = run.Start(context.Background())
	again := ""
	for _, p := range prompts {
		if strings.Contains(p, "sent it back, saying") && strings.Contains(p, "HELLO, WORLD") {
			again = p
		}
	}
	if again == "" {
		t.Error("the author was never handed the person's notes")
	}
	mu.Lock()
	defer mu.Unlock()
	if asked < 2 {
		t.Errorf("the person was asked %d time(s), not again after sending it back", asked)
	}
}

// Two changes in flight on the same ground: when another lands on a file
// while this one is carried out, this one's landing stops rather than undo
// it, and says why.
func TestALandingDoesNotUndoAnotherChange(t *testing.T) {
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
	if v := run.View(); v.Areas[6] != Failed {
		t.Errorf("areas: %v", v.Areas)
	}
	if b, _ := os.ReadFile(filepath.Join(repo, "greet.go")); string(b) != other {
		t.Errorf("the other change was undone:\n%s", b)
	}
	if !strings.Contains(err.Error(), "greet.go was changed") && !strings.Contains(fmt.Sprint(run.View().Steps), "greet.go was changed") {
		t.Errorf("the landing does not say what moved: %v", err)
	}
}

// A change whose landing stopped on another change's edits of the same
// lines is not landed again as it was when resumed: that would only stop
// again. Its units are executed again, on the estate as it is now.
func TestAChangeTheEstateMovedOverIsExecutedAgainWhenResumed(t *testing.T) {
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
	accept := func(run **Run) func() {
		return func() {
			if v := (*run).View(); v.Question != "" {
				go (*run).Accept()
			}
		}
	}
	var first *Run
	first = New(cfg, repo, "make it possible to shout the greeting", accept(&first))
	if err := first.Start(context.Background()); err == nil {
		t.Fatal("the change landed on ground that moved under it")
	}
	var run *Run
	run, err := Resume(cfg, repo, first.View().Dir, accept(&run))
	if err != nil {
		t.Fatal(err)
	}
	if run.from != 3 || !strings.Contains(run.redo, "greet.go") {
		t.Fatalf("resumed from %d, redo %q", run.from, run.redo)
	}
	if err := run.Start(context.Background()); err != nil {
		for _, s := range run.View().Steps {
			t.Logf("%d %s", s.Area, s.Text)
		}
		t.Fatalf("executed again on the estate as it is now, it did not land: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(repo, "greet.go")); !strings.Contains(string(b), "Shout") {
		t.Errorf("greet.go:\n%s", b)
	}
}

// Admission names every other change in flight whose scope meets this one's.
func TestAdmissionNamesChangesInFlight(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	in := filepath.Join(repo, "changes", "louder")
	if err := os.MkdirAll(in, 0o755); err != nil {
		t.Fatal(err)
	}
	other := artifact.SpecDoc{Name: "louder", ID: "SPEC-009", Intent: "INT-009", Class: "C3", Included: []string{"greet.go"},
		Criteria: []artifact.CriterionRow{{ID: "CR-009-01", Criterion: "c", When: "w", Then: "t", Plan: "not-required", Procedure: "machine", Evidence: "test-run"}}}
	if err := artifact.Write(in, artifact.Specification, other.Markdown()); err != nil {
		t.Fatal(err)
	}
	est := estate.NewLocal()
	cfg := Config{Model: stubModel{answer: spec}, Executor: stubExecutor{files: map[string]string{
		"shout_test.go": "package greet\n\nimport \"testing\"\n\nfunc TestShout(t *testing.T) {\n\tif Shout(\"a\") != \"HELLO, A\" {\n\t\tt.Fatal()\n\t}\n}\n",
		"greet.go":      "package greet\n\nimport \"strings\"\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n\nfunc Shout(n string) string { return strings.ToUpper(Greet(n)) }\n",
	}}, Estate: est, Gate: gate.New(est), Person: "a test"}
	var run *Run
	run = New(cfg, repo, "shout", func() {
		if v := run.View(); v.Question != "" {
			go run.Accept()
		}
	})
	_ = run.Start(context.Background())
	b, _ := os.ReadFile(filepath.Join(run.View().Dir, "03-admission.md"))
	if !strings.Contains(string(b), "louder") || !strings.Contains(string(b), "greet.go") {
		t.Errorf("admission does not name the change in flight on the same ground:\n%s", b)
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

// A change whose ground moved, where the other change's edits are apart
// from its own, lands merged with them: neither undoes the other, and the
// record says the suite passed on the merged ground.
func TestAMovedChangeLandsMerged(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	est := estate.NewLocal()
	other := "// Package greet greets.\npackage greet\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n"
	cfg := Config{
		Model: stubModel{answer: spec},
		Executor: stubExecutor{files: map[string]string{
			"shout_test.go": "package greet\n\nimport \"testing\"\n\nfunc TestShout(t *testing.T) {\n\tif Shout(\"a\") != \"HELLO, A\" {\n\t\tt.Fatal()\n\t}\n}\n",
			"greet.go":      "package greet\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n\nfunc Shout(n string) string { return \"HELLO, \" + strings.ToUpper(n) }\n\nvar _ = strings.ToUpper\n",
		}, meanwhile: func() { _ = os.WriteFile(filepath.Join(repo, "greet.go"), []byte(other), 0o644) }},
		Estate: est, Gate: gate.New(est), Person: "a test",
	}
	// The stub's greet.go needs strings imported; the import goes where
	// the other change does not reach.
	files := cfg.Executor.(stubExecutor).files
	files["greet.go"] = strings.Replace(files["greet.go"], "package greet\n\nfunc Greet", "package greet\n\nimport \"strings\"\n\nfunc Greet", 1)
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
		t.Fatalf("the change did not land: %v", err)
	}
	b, _ := os.ReadFile(filepath.Join(repo, "greet.go"))
	if s := string(b); !strings.Contains(s, "// Package greet greets.") || !strings.Contains(s, "func Shout") {
		t.Errorf("one change undid the other:\n%s", s)
	}
	if rec, _ := os.ReadFile(filepath.Join(run.View().Dir, "record.md")); !strings.Contains(string(rec), "merged onto the estate as it is now") {
		t.Errorf("the record does not say the change was merged:\n%s", rec)
	}
}

func TestARequirementIsNumberedOnce(t *testing.T) {
	t.Parallel()
	for _, q := range []string{"FR-2 : Shout shouts.", "FR-2 — Shout shouts.", "FR-2. Shout shouts.", "Shout shouts."} {
		if got := requirementText(q, 2); got != "Shout shouts." {
			t.Errorf("%q gave %q", q, got)
		}
	}
}

// A change is carried again in its own folder, from its plan or from its
// specification: what it wrote from there on is kept under superseded/, the
// record says it was reopened, and it lands again passing the gate.
func TestAReopenedChangeIsCarriedAgain(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	est := estate.NewLocal()
	files := map[string]string{
		"shout_test.go": "package greet\n\nimport \"testing\"\n\nfunc TestShout(t *testing.T) {\n\tif Shout(\"a\") != \"HELLO, A\" {\n\t\tt.Fatal()\n\t}\n}\n",
		"greet.go":      "package greet\n\nimport \"strings\"\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n\nfunc Shout(n string) string { return strings.ToUpper(Greet(n)) }\n",
	}
	var prompts []string
	cfg := Config{Model: stubModel{spec, &prompts}, Executor: stubExecutor{files: files}, Estate: est, Gate: gate.New(est), Person: "a test"}
	carry := func(run *Run) {
		t.Helper()
		run.changed = func() {
			if v := run.View(); v.Question != "" {
				go run.Accept()
			}
		}
		if err := run.Start(context.Background()); err != nil {
			for _, s := range run.View().Steps {
				t.Logf("%d %s", s.Area, s.Text)
			}
			t.Fatalf("the change did not land: %v", err)
		}
	}
	first := New(cfg, repo, "make it possible to shout the greeting", nil)
	carry(first)
	dir := first.View().Dir
	for i, from := range []int{2, 1} {
		// What the person asks for is new behaviour: tests that fail on the
		// estate as the first landing left it, and code that passes them.
		bang := strings.Repeat("!", i+1)
		files["shout_test.go"] = "package greet\n\nimport \"testing\"\n\nfunc TestShout(t *testing.T) {\n\tif Shout(\"a\") != \"HELLO, A" + bang + "\" {\n\t\tt.Fatal()\n\t}\n}\n"
		files["greet.go"] = "package greet\n\nimport \"strings\"\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n\nfunc Shout(n string) string { return strings.ToUpper(Greet(n)) + \"" + bang + "\" }\n"
		prompts = nil
		again := cfg
		again.Planner = planned{stubModel{spec, &prompts}, plan}
		run, err := Reopen(again, repo, dir, from, "shout with an exclamation mark", nil)
		if err != nil {
			t.Fatal(err)
		}
		carry(run)
		if run.View().Dir != dir {
			t.Errorf("reopened into %s, not its own folder", run.View().Dir)
		}
		handed := strings.Join(prompts, "\n")
		if !strings.Contains(handed, "shout with an exclamation mark") {
			t.Errorf("from %d: the person's words were not handed on", from)
		}
		c, err := artifact.Load(dir)
		if err != nil {
			t.Fatal(err)
		}
		if rep := cfg.Gate.Check(context.Background(), c); !rep.Passed() {
			t.Errorf("from %d: the change does not pass the gate again: %v", from, rep.Problems())
		}
		reopened := 0
		for _, cr := range c.Meta.Record {
			if cr.Stage == "reopened" {
				reopened++
			}
		}
		if reopened == 0 || c.Meta.Intent.ID != "INT-001" {
			t.Errorf("from %d: the record does not say it was reopened, or the number moved: %d, %s", from, reopened, c.Meta.Intent.ID)
		}
	}
	for _, kept := range []string{"superseded/1/02-plan.json", "superseded/2/01-specification.json", "superseded/2/change.md"} {
		if _, err := os.Stat(filepath.Join(dir, kept)); err != nil {
			t.Errorf("%s was not kept", kept)
		}
	}
	if _, err := Reopen(cfg, repo, dir, 3, "x", nil); err == nil {
		t.Error("reopened from area 3")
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

// A change that stopped is carried on from where it stopped, in its own
// folder, without doing again what it finished, and lands passing the gate.
func TestAStoppedChangeIsResumed(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"shout_test.go": "package greet\n\nimport \"testing\"\n\nfunc TestShout(t *testing.T) {\n\tif Shout(\"a\") != \"HELLO, A\" {\n\t\tt.Fatal()\n\t}\n}\n",
		"greet.go":      "package greet\n\nimport \"strings\"\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n\nfunc Shout(n string) string { return strings.ToUpper(Greet(n)) }\n",
	}
	land := func(t *testing.T, cfg Config, run *Run) {
		t.Helper()
		run.changed = func() {
			if v := run.View(); v.Question != "" {
				go run.Accept()
			}
		}
		if err := run.Start(context.Background()); err != nil {
			for _, s := range run.View().Steps {
				t.Logf("%d %s", s.Area, s.Text)
			}
			t.Fatalf("it did not land: %v", err)
		}
		c, err := artifact.Load(run.View().Dir)
		if err != nil {
			t.Fatal(err)
		}
		if rep := cfg.Gate.Check(context.Background(), c); !rep.Passed() {
			t.Errorf("it does not pass the gate: %v", rep.Problems())
		}
		if !slices.ContainsFunc(c.Meta.Record, func(e meta.Crossing) bool { return strings.HasPrefix(e.Note, acceptedNote) }) {
			t.Error("the record does not say the criteria were accepted")
		}
	}
	t.Run("at the specification", func(t *testing.T) {
		t.Parallel()
		repo := estateFixture(t)
		est := estate.NewLocal()
		var prompts []string
		cfg := Config{Model: stubModel{spec, &prompts}, Executor: stubExecutor{files: files}, Estate: est, Gate: gate.New(est), Person: "a test"}
		ctx, stop := context.WithCancel(context.Background())
		var first *Run
		first = New(cfg, repo, "make it possible to shout the greeting", func() {
			if first.View().Question != "" {
				stop() // the person never answers: the window is closed
			}
		})
		if err := first.Start(ctx); err == nil {
			t.Fatal("the run did not stop")
		}
		written := len(prompts)
		run, err := Resume(cfg, repo, first.View().Dir, nil)
		if err != nil {
			t.Fatal(err)
		}
		if run.from != 1 || !run.resumed {
			t.Fatalf("resumed from %d", run.from)
		}
		land(t, cfg, run)
		for _, p := range prompts[written:] {
			if strings.HasPrefix(p, "The task, as a person wrote it") {
				t.Error("the specification was written again")
			}
		}
	})
	t.Run("after the criteria were accepted", func(t *testing.T) {
		t.Parallel()
		repo := estateFixture(t)
		est := estate.NewLocal()
		var prompts []string
		cfg := Config{Model: stubModel{spec, &prompts}, Executor: stubExecutor{files: files}, Estate: est, Gate: gate.New(est), Person: "a test"}
		ctx, stop := context.WithCancel(context.Background())
		var first *Run
		first = New(cfg, repo, "make it possible to shout the greeting", func() {
			if first.View().Question != "" {
				stop()
			}
		})
		if err := first.Start(ctx); err == nil {
			t.Fatal("the run did not stop")
		}
		// Accepted, and stopped before the plan was kept.
		if err := first.record("specification", first.id("SPEC"), acceptedNote+"a test"); err != nil {
			t.Fatal(err)
		}
		run, err := Resume(cfg, repo, first.View().Dir, nil)
		if err != nil {
			t.Fatal(err)
		}
		if run.from != 2 || run.resumed {
			t.Fatalf("resumed from %d, the specification put to the person again: %v", run.from, run.resumed)
		}
		var asked []string
		var mu sync.Mutex
		run.changed = func() {
			if v := run.View(); v.Question != "" {
				mu.Lock()
				asked = append(asked, v.Question)
				mu.Unlock()
				go run.Accept()
			}
		}
		if err := run.Start(context.Background()); err != nil {
			t.Fatalf("it did not land: %v", err)
		}
		mu.Lock()
		defer mu.Unlock()
		for _, q := range asked {
			if strings.HasPrefix(q, "Is this the change you want") {
				t.Errorf("the criteria accepted were put to the person again: %q", q)
			}
		}
	})
	t.Run("stopped by request", func(t *testing.T) {
		t.Parallel()
		repo := estateFixture(t)
		est := estate.NewLocal()
		cfg := Config{Model: stubModel{answer: spec}, Executor: stubExecutor{files: files}, Estate: est, Gate: gate.New(est), Person: "a test"}
		var first *Run
		var asked sync.Once // what changed is said from every goroutine the run works in
		first = New(cfg, repo, "make it possible to shout the greeting", func() {
			if v := first.View(); v.Question != "" {
				asked.Do(func() {
					go func() {
						if err := Stop(v.Dir, "someone in another window"); err != nil {
							t.Error(err)
						}
					}()
				})
			}
		})
		if err := first.Start(context.Background()); err == nil {
			t.Fatal("the run did not stop when asked")
		}
		c, err := artifact.Load(first.View().Dir)
		if err != nil {
			t.Fatal(err)
		}
		if last := c.Meta.Record[len(c.Meta.Record)-1]; last.Stage != "stopped" || !strings.Contains(last.Note, "someone in another window") {
			t.Errorf("the record does not say who stopped it: %+v", last)
		}
		run, err := Resume(cfg, repo, first.View().Dir, nil)
		if err != nil {
			t.Fatal(err)
		}
		land(t, cfg, run)
	})
	t.Run("in execution", func(t *testing.T) {
		t.Parallel()
		repo := estateFixture(t)
		est := estate.NewLocal()
		fail := true
		cfg := Config{Model: stubModel{answer: spec}, Executor: failing{stubExecutor{files: files}, &fail}, Estate: est, Gate: gate.New(est), Person: "a test"}
		first := New(cfg, repo, "make it possible to shout the greeting", nil)
		first.changed = func() {
			if first.View().Question != "" {
				go first.Accept()
			}
		}
		if err := first.Start(context.Background()); err == nil {
			t.Fatal("the run did not stop")
		}
		if c, _ := artifact.Load(first.View().Dir); c.Meta.Record[len(c.Meta.Record)-1].Stage != "stopped" {
			t.Errorf("the record does not say the run stopped: %+v", c.Meta.Record[len(c.Meta.Record)-1])
		}
		run, err := Resume(cfg, repo, first.View().Dir, nil)
		if err != nil {
			t.Fatal(err)
		}
		if run.from != 3 {
			t.Fatalf("resumed from %d", run.from)
		}
		land(t, cfg, run)
	})
	t.Run("after execution", func(t *testing.T) {
		t.Parallel()
		repo := estateFixture(t)
		est := estate.NewLocal()
		cfg := Config{Model: stubModel{answer: spec}, Executor: stubExecutor{files: files}, Estate: est, Gate: gate.New(est), Person: "a test"}
		first := New(cfg, repo, "make it possible to shout the greeting", nil)
		land(t, cfg, first)
		dir := first.View().Dir
		// Every file the change may write had its prior state kept, the
		// tests it wrote among them: one it made had none.
		if _, existed, known := artifact.Prior(dir, "shout_test.go"); !known || existed {
			t.Errorf("the test file the change made: known %v, existed %v", known, existed)
		}
		if _, existed, known := artifact.Prior(dir, "greet_test.go"); !known || !existed {
			t.Errorf("the suite's test file: known %v, existed %v", known, existed)
		}
		// As if it had stopped before it was judged: the code back as it
		// was, no assurance, no landing.
		for _, name := range []string{"05-assurance.json", "05-assurance.md", "06-landing.json", "06-landing.md"} {
			os.Remove(filepath.Join(dir, name))
		}
		b, _ := os.ReadFile(filepath.Join(dir, "baseline", "greet.go.before"))
		os.WriteFile(filepath.Join(repo, "greet.go"), b, 0o644)
		os.Remove(filepath.Join(repo, "shout_test.go"))
		run, err := Resume(cfg, repo, dir, nil)
		if err != nil {
			t.Fatal(err)
		}
		if run.from != 5 {
			t.Fatalf("resumed from %d", run.from)
		}
		land(t, cfg, run)
		if b, _ := os.ReadFile(filepath.Join(repo, "greet.go")); !strings.Contains(string(b), "Shout") {
			t.Error("the candidate did not land")
		}
	})
}

// A specification written before the model said which tests are written
// first says it through its arbiters: those it keeps out of its scope that
// the estate does not hold yet.
func TestTheTestsWrittenFirstAreInferred(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	s := &meta.Specification{Name: "x", Scope: meta.Scope{Included: []string{"greet.go"}, Excluded: []string{"shout_test.go", "greet_test.go"}},
		Criteria: []meta.Criterion{{ID: "CR-001-01"}, {ID: "CR-001-02"}},
		Arbiters: []meta.Arbiter{{Path: "shout_test.go", Arbitrates: "CR-001-01"}, {Path: "greet_test.go", Arbitrates: "CR-001-02"}}}
	d := draftOf(&meta.Intent{Statement: "s"}, s, repo)
	if !slices.Equal(d.NewTests, []string{"shout_test.go"}) || !slices.Equal(d.SuiteTests, []string{"greet_test.go"}) || !d.Criteria[0].New || d.Criteria[1].New {
		t.Errorf("inferred %v, %v, %+v", d.NewTests, d.SuiteTests, d.Criteria)
	}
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

// What only a person can see is affirmed by the person reading the finished
// change: no test is written for it, and the assurance asks. An affirmation
// lands the change; a refusal carries it again with what the person said,
// twice at most, and a change never affirmed does not land.
func TestAPersonAffirmsWhatOnlyAPersonCanSee(t *testing.T) {
	t.Parallel()
	human := strings.Replace(spec, `{"criterion":"Nothing else moves"`, `{"criterion":"The greeting reads well","when":"a person reads a shouted greeting","then":"it reads as a greeting, not as an error","plan":"not-required","threshold":"the person's word","judged_by_new_tests":false,"procedure":"human"},
 {"criterion":"Nothing else moves"`, 1)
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

// A change stopped because the person did not affirm it, resumed and
// refused again, is carried again from admission all the same.
func TestARefusedChangeResumedIsMended(t *testing.T) {
	t.Parallel()
	human := strings.Replace(spec, `{"criterion":"Nothing else moves"`, `{"criterion":"The greeting reads well","when":"a person reads a shouted greeting","then":"it reads as a greeting, not as an error","plan":"not-required","threshold":"the person's word","judged_by_new_tests":false,"procedure":"human"},
 {"criterion":"Nothing else moves"`, 1)
	files := map[string]string{
		"shout_test.go": "package greet\n\nimport \"testing\"\n\nfunc TestShout(t *testing.T) {\n\tif Shout(\"a\") != \"HELLO, A\" {\n\t\tt.Fatal()\n\t}\n}\n",
		"greet.go":      "package greet\n\nimport \"strings\"\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n\nfunc Shout(n string) string { return strings.ToUpper(Greet(n)) }\n",
	}
	repo := estateFixture(t)
	est := estate.NewLocal()
	cfg := Config{Model: planned{stubModel{answer: human}, humanPlan}, Executor: stubExecutor{files: files}, Estate: est, Gate: gate.New(est), Person: "a test"}
	answer := func(run **Run, refuse *int) func() {
		return func() {
			v := (*run).View()
			if v.Question == "" {
				return
			}
			if v.Areas[5] == Waiting && *refuse > 0 {
				*refuse--
				go (*run).Refuse("it reads like an error", nil)
				return
			}
			go (*run).Accept()
		}
	}
	var first *Run
	refuse := 1 + tuning.Default().Flow.Refusals
	first = New(cfg, repo, "make it possible to shout the greeting", answer(&first, &refuse))
	if err := first.Start(context.Background()); err == nil {
		t.Fatal("a change never affirmed landed")
	}
	var run *Run
	refuse = 1
	run, err := Resume(cfg, repo, first.View().Dir, answer(&run, &refuse))
	if err != nil {
		t.Fatal(err)
	}
	if err := run.Start(context.Background()); err != nil {
		t.Fatalf("refused once on resuming, then affirmed, it did not land: %v", err)
	}
}

// A change whose tests, written first, pass on the estate as it stands asks
// for what holds already: it is closed saying so, nothing is changed, and it
// passes the gate.
func TestWhatHoldsAlreadyIsAnAnswer(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	est := estate.NewLocal()
	cfg := Config{Model: stubModel{answer: spec}, Estate: est, Gate: gate.New(est), Person: "a test",
		Executor: stubExecutor{files: map[string]string{
			"shout_test.go": "package greet\n\nimport \"testing\"\n\nfunc TestShout(t *testing.T) {\n\tif Greet(\"a\") != \"Hello, a\" {\n\t\tt.Fatal()\n\t}\n}\n",
			"greet.go":      "package greet\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n",
		}}}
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
}

// A run stopped while it carried a change again with what the person said
// is resumed with it; once the change is admitted again, it is spent.
func TestAMendStoppedIsResumedWithThePersonsWords(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	add := func(stage, note string) {
		if err := artifact.AppendRecord(dir, "a-change", meta.Crossing{At: today(), Stage: stage, Object: "SPEC-001", Note: note}); err != nil {
			t.Fatal(err)
		}
	}
	add("admission", "admitted")
	add("execution", mendNote+"the border is missing")
	add("stopped", "stopped in area 4")
	if got, _ := mendOf(dir); got != "the border is missing" {
		t.Errorf("resumed with %q", got)
	}
	add("admission", "admitted again")
	if got, _ := mendOf(dir); got != "" {
		t.Errorf("an admitted mend is resumed with again: %q", got)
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

// A specification's scope and tests are paths of files; an entry that
// names a test in its file, or says something of it, sends the draft back.
func TestScopeAndTestsArePaths(t *testing.T) {
	t.Parallel()
	ok := draft{Slug: "s", Statement: "s", Criteria: []draftCriterion{{New: true}}, Class: "C3", Scope: []string{"greeting.py", "web/a.spec.ts"}, NewTests: []string{"test_greeting.py"}}
	ok.Document.Summary, ok.Document.Flows, ok.Document.Requirements, ok.Document.Interfaces, ok.Document.Components = "s", []string{"f"}, []string{"r"}, []string{"i"}, []string{"c"}
	if why := ok.problem(); why != "" {
		t.Fatalf("a draft of paths was sent back: %s", why)
	}
	for _, bad := range []string{"test_greeting.py::FarewellTest.test_a", "greeting_test.go:TestX", "test_greeting.py — added class GreetInTest"} {
		d := ok
		d.NewTests = []string{bad}
		if why := d.problem(); !strings.Contains(why, "is not the path of a file") {
			t.Errorf("%q passed: %q", bad, why)
		}
	}
}

// Tests the estate's runner did not run have not passed: that they ran is
// read from what the runner said.
func TestTestsThatDidNotRunDidNotPass(t *testing.T) {
	t.Parallel()
	for out, none := range map[string]bool{
		"ok  \texample.com/greeting\t0.257s [no tests to run]\n": true,
		"Ran 0 tests in 0.000s\n\nOK\n":                          true,
		"ℹ tests 0\nℹ pass 0\n":                                  true,
		"ok  \texample.com/greeting\t0.2s\n":                     false,
		"--- PASS: TestTitle (0.00s)\nok\n[no tests to run]\n":   false,
	} {
		if got := nothingRan(out, []string{"TestTitle"}); got != none {
			t.Errorf("nothingRan(%q) = %v, want %v", out, got, none)
		}
	}
}

// The tests a file declares are read as its language declares them.
func TestTestsAreReadInTheirLanguage(t *testing.T) {
	t.Parallel()
	for file, c := range map[string]struct {
		content string
		want    []string
	}{
		"a_test.go":  {"func TestA(t *testing.T) {}\nfunc helper() {}\nfunc TestB(t *testing.T) {}\n", []string{"TestA", "TestB"}},
		"test_a.py":  {"class T(unittest.TestCase):\n    def test_a(self):\n        pass\n    async def test_b(self):\n        pass\n    def helper(self): pass\n", []string{"test_a", "test_b"}},
		"a.test.js":  {"test(\"greet names the person\", () => {});\nit('says goodbye', () => {});\ndescribe(\"x\", () => {});\n", []string{"greet names the person", "says goodbye"}},
		"lib.rs":     {"#[test]\nfn adds() {}\n#[test]\n#[should_panic]\npub fn panics() {}\nfn helper() {}\n", []string{"adds", "panics"}},
		"ATest.java": {"@Test\nvoid greets() {}\n@Test public void bids() {}\n", []string{"greets", "bids"}},
		"README.md":  {"func TestNothing", nil},
	} {
		if got := testsIn(file, c.content); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", file, got, c.want)
		}
	}
}

// The estate's own runner, where it keeps one, runs the tests; its language
// still gives an agent its build and its check of one file.
func TestARunnerTheEstateKeepsAndItsLanguage(t *testing.T) {
	t.Parallel()
	repo := t.TempDir()
	for f, s := range map[string]string{"go.mod": "module m\n", "test.sh": "#!/bin/sh\n"} {
		if err := os.WriteFile(filepath.Join(repo, f), []byte(s), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	p, ok := detect(repo)
	if !ok || p.name != "test.sh" || p.format == nil || len(p.build) == 0 {
		t.Fatalf("a Go estate with its own runner lost its language: %+v", p)
	}
	if got := p.only([]string{"TestA", "greet (names)"}); !slices.Equal(got, []string{"test.sh", "TestA", `greet \(names\)`}) {
		t.Errorf("the runner was asked %q", got)
	}
	if got := quickCheck([]string{"a.py", "b.py"}); !slices.Equal(got, []string{"python3", "-m", "py_compile", "a.py", "b.py"}) {
		t.Errorf("python's check: %q", got)
	}
	if got := quickCheck([]string{"a.js"}); !slices.Equal(got, []string{"node", "--check", "a.js"}) {
		t.Errorf("node's check: %q", got)
	}
}

// An agent asks the estate's model where a name is defined and who uses
// it, and is answered with places and their lines.
func TestTheEstateAnswersAnAgentByName(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	g := estateGraph{repo: estate.NewLocal().Repo(repo), root: repo}
	def, err := g.Defined("Greet")
	if err != nil || !strings.Contains(def, "greet.go:") || !strings.Contains(def, "func Greet") {
		t.Errorf("Greet is defined at %q (%v)", def, err)
	}
	if none, _ := g.Defined("Nowhere"); !strings.Contains(none, "defined nowhere") {
		t.Errorf("a name defined nowhere: %q", none)
	}
	callers, err := g.Callers("Greet")
	if err != nil || !strings.Contains(callers, "_test.go:") {
		t.Errorf("Greet is called from %q (%v)", callers, err)
	}
}

// Every language the framework knows says, from its table alone, how its
// estates are recognised and how its runner reports each test — or, where
// it writes no report, how it says it ran none; and the tests of every file
// of it are read from its tree, Go's by go/ast. A Gradle build script
// declares no test.
func TestEachLanguageIsOneEntry(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	for _, l := range languages {
		if l.name == "" || len(l.marks) == 0 || len(l.exts) == 0 || (l.report == nil && l.noneRan == nil) {
			t.Errorf("%q leaves out what every language says: %+v", l.name, l)
		}
		for _, e := range l.exts {
			if _, ok := reader.Tests("a"+e, nil); !ok && e != ".go" && e != ".kts" {
				t.Errorf("the tests of a %s file are not read from its tree", e)
			}
		}
		for _, e := range l.exts {
			if seen[e] {
				t.Errorf("%s is claimed by two languages", e)
			}
			seen[e] = true
		}
	}
	for file, want := range map[string]string{"a_test.go": "go test", "test_a.py": "pytest", "a.test.ts": "node --test", "lib.rs": "cargo test", "ATest.kt": "gradle test"} {
		if l, ok := languageOfFile(file); !ok || l.name != want {
			t.Errorf("%s is read as %q, want %q", file, l.name, want)
		}
	}
}

// Every unit waits for what it builds on — an earlier unit that writes a
// file it writes or reads — and the last unit for all.
func TestEachUnitWaitsForWhatItBuildsOn(t *testing.T) {
	t.Parallel()
	r := &Run{units: []unit{
		{scope: []string{"a.go"}},
		{scope: []string{"b.go"}},
		{scope: []string{"b.go", "c.go"}},
		{scope: []string{"d.go"}, reads: []string{"a.go"}},
		{scope: []string{"e.go"}},
	}}
	got := r.dependencies()
	want := [][]int{nil, nil, {1}, {0}, {0, 1, 2, 3}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("dependencies %v, want %v", got, want)
	}
}

// Go's build says whose fault a missing name is: one missing from a package
// the unit does not write into is the file's that uses it; one missing from
// a package it writes into is what the unit is to declare; a failed
// assertion blames no file.
func TestWhoseFaultAMissingNameIs(t *testing.T) {
	t.Parallel()
	l, _ := languageOfFile("a.go")
	read := faultsOf(l, []string{"internal/cli/resolve.go"})
	fs := read("internal/flow/advise_test.go:177:46: m.usage.Out undefined (type llm.Usage has no field or method Out)\n" +
		"internal/cli/resolve_test.go:12:3: undefined: cli.Resolve\n" +
		"    advise_test.go:57: got 2 paths, want 3\n")
	if len(fs) != 2 || fs[0].File != "internal/flow/advise_test.go" || fs[0].Missing || fs[1].File != "internal/cli/resolve_test.go" || !fs[1].Missing {
		t.Errorf("faults %+v", fs)
	}
}

// A test file written into a folder under the wrong package breaks every
// importer of that folder, and Go blames the importer's line; the files it
// says disagree are at fault too, so the one the unit wrote is its own to
// mend.
func TestAFolderOfTwoPackagesBlamesItsFiles(t *testing.T) {
	t.Parallel()
	l, _ := languageOfFile("a.go")
	fs := faultsOf(l, []string{"deploy_test.go"})("found packages main (deploy_test.go) and iflow (iflow.go) in /tmp/ws\n" +
		"internal/screen/cli/desk.go:11:2: import \"example.com/iflow\" is a program, not an importable package\n")
	var files []string
	for _, f := range fs {
		files = append(files, f.File)
	}
	if want := []string{"/tmp/ws/deploy_test.go", "/tmp/ws/iflow.go", "internal/screen/cli/desk.go"}; !slices.Equal(files, want) {
		t.Errorf("faults in %v, want %v", files, want)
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

// Node names a failing file inside a stack frame's parentheses; the file is
// what is between them.
func TestANodeFaultIsTheFileInItsFrame(t *testing.T) {
	t.Parallel()
	l, _ := languageOfFile("a.js")
	fs := faultsOf(l, []string{"greeting.js"})("    at TestContext.<anonymous> (/private/var/ws/shout.test.js:7:10)\n")
	if len(fs) != 1 || fs[0].File != "/private/var/ws/shout.test.js" {
		t.Errorf("faults %+v", fs)
	}
}

// A unit whose files do not fit what one agent is handed goes back to its
// planner, to be divided; a unit of one file too long for it cannot be
// divided, and its agent reads that file by parts.
func TestAUnitTooLargeForOneAgentIsSentBack(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	long := "package greet\n\n" + strings.Repeat("// a line of the long file, to give it weight\n", 200)
	for _, f := range []string{"a.go", "b.go"} {
		if err := os.WriteFile(filepath.Join(repo, f), []byte(long), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r := &Run{repo: repo, dir: t.TempDir(), cfg: Config{Estate: estate.NewLocal(), Bounds: tuning.Set{Flow: tuning.Flow{PackTokens: 3000}}}}
	if why := r.oversized(unit{scope: []string{"a.go", "b.go"}}); !strings.Contains(why, "divide it") {
		t.Errorf("a unit changing two files over the budget was let be: %q", why)
	}
	if why := r.oversized(unit{scope: []string{"greet.go"}, reads: []string{"a.go", "b.go"}}); why != "" {
		t.Errorf("a unit was sent back for what it only reads, which is outlined where it does not fit: %q", why)
	}
	if why := r.oversized(unit{scope: []string{"a.go"}}); why != "" {
		t.Errorf("a unit of one file was sent back, though no plan can divide it: %q", why)
	}
	if why := r.oversized(unit{scope: []string{"greet.go"}, reads: []string{"greet_test.go"}}); why != "" {
		t.Errorf("a small unit was sent back: %q", why)
	}
}

// The author of a specification is told what the project is for, in its
// own words, within its budget, by whole paragraphs from the beginning.
func TestTheAuthorIsToldWhatTheProjectIsFor(t *testing.T) {
	t.Parallel()
	repo := t.TempDir()
	readme := "# Shop\n\nA shop for books.\n\n" + strings.Repeat("A long paragraph of detail. ", 400)
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte(readme), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "AGENTS.md"), []byte("Keep it small.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := aims(repo, 500)
	if !strings.Contains(got, "A shop for books.") || strings.Contains(got, "long paragraph") {
		t.Errorf("not the beginning within the budget:\n%s", got)
	}
	if aims(t.TempDir(), 500) != "" {
		t.Error("a project that says nothing of itself was given words")
	}
}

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

// What a unit reads exists, or a unit before it writes it: a file only a
// later unit will write is not there to read, and the plan goes back to its
// planner to mend.
func TestWhatAUnitMayRead(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	r := &Run{repo: repo, dir: t.TempDir(), cfg: Config{Estate: estate.NewLocal()}, changed: func() {}}
	plan := func(reads string, first bool) planDraft {
		var p planDraft
		reader := `{"title":"reader","scope":["shout_test.go"],"criteria":["CR-001-01"],"objective":"o","tasks":["t"],"reads":["` + reads + `"]}`
		writer := `{"title":"writer","scope":["greet.go","loud.go"],"criteria":["CR-001-01"],"objective":"o","tasks":["t"]}`
		js := `{"units":[` + reader + `,` + writer + `]}`
		if !first {
			js = `{"units":[` + writer + `,` + reader + `]}`
		}
		if err := json.Unmarshal([]byte(js), &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if _, why := r.unitsOf(plan("greet.go", true)); why != "" {
		t.Errorf("a unit reading a file that exists was not let read it: %s", why)
	}
	if _, why := r.unitsOf(plan("loud.go", true)); !strings.Contains(why, "neither exists nor is written before it") {
		t.Errorf("a unit reading what only a later unit writes was let be: %q", why)
	}
	if _, why := r.unitsOf(plan("loud.go", false)); why != "" {
		t.Errorf("a unit reading what an earlier unit writes was not let read it: %s", why)
	}
}

// A carrying that sends the change back keeps saying so through the
// scheduler: it is not read as a failure, which would stop the run.
func TestASentBackIsNotAFailure(t *testing.T) {
	t.Parallel()
	s := &scheduler{r: &Run{}}
	sb := &sentBack{area: 2, unit: "WU-1", why: "what it relies on is nowhere"}
	if out := s.outcomeOf(finished{err: fmt.Errorf("wrapped: %w", sb)}); out != outSentBack {
		t.Errorf("a carrying sent back was read as outcome %d", out)
	}
}

// A criterion about behaviour the change makes is judged by new tests:
// one left to the existing tests, which pass before the change, is sent
// back to the author.
func TestNewBehaviourIsJudgedByNewTests(t *testing.T) {
	t.Parallel()
	var d draft
	if err := json.Unmarshal([]byte(spec), &d); err != nil {
		t.Fatal(err)
	}
	if why := d.problem(); why != "" {
		t.Fatalf("the fixture is refused: %s", why)
	}
	d.Criteria[0].New = false
	if why := d.problem(); !strings.Contains(why, "no new test judges it") {
		t.Errorf("new behaviour left to the existing tests was let be: %q", why)
	}
	d.Criteria[0].New, d.NewTests = true, nil
	if why := d.problem(); !strings.Contains(why, "no new test judges it") {
		t.Errorf("new behaviour with no new test file was let be: %q", why)
	}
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
 {"criterion":"Nothing else moves","when":"the whole suite is run","then":"it stands as before","plan":"not-required","threshold":"identical","judged_by_new_tests":false,"procedure":"machine"}],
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

// A specification that says it takes the short route and is not a change
// the short route carries is sent back to its author, told why and that the
// full route is open to it.
func TestTheShortRouteIsOnlyForASmallChange(t *testing.T) {
	var d draft
	if err := json.Unmarshal([]byte(spec), &d); err != nil {
		t.Fatal(err)
	}
	if p := d.problems(); len(p) > 0 {
		t.Fatalf("the full route: %v", p)
	}
	d.Route = "short"
	said := strings.Join(d.problems(), "; ")
	for _, want := range []string{"writes new tests", "take the full route"} {
		if !strings.Contains(said, want) {
			t.Errorf("%q is not said: %s", want, said)
		}
	}
	// Code no test judges is not the short route's, nor new behaviour.
	d.NewTests, d.Class = nil, "C3"
	for i := range d.Criteria {
		d.Criteria[i].New, d.Criteria[i].Procedure = false, "human"
	}
	said = strings.Join(d.problems(), "; ")
	for _, want := range []string{"class C3", "changes code (greet.go) and no criterion is judged by a test"} {
		if !strings.Contains(said, want) {
			t.Errorf("%q is not said: %s", want, said)
		}
	}
	d.Route = "quick"
	if !strings.Contains(strings.Join(d.problems(), "; "), `route "quick"`) {
		t.Error("a route that is none is not refused")
	}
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
