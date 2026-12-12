package flow

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/igannytskyi/iflow/internal/agent/llm"
	"github.com/igannytskyi/iflow/internal/estate"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/method/gate"
)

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

func TestARequirementIsNumberedOnce(t *testing.T) {
	t.Parallel()
	for _, q := range []string{"FR-2 : Shout shouts.", "FR-2 — Shout shouts.", "FR-2. Shout shouts.", "Shout shouts."} {
		if got := requirementText(q, 2); got != "Shout shouts." {
			t.Errorf("%q gave %q", q, got)
		}
	}
}

// A specification's scope and tests are paths of files; an entry that
// names a test in its file, or says something of it, sends the draft back.
func TestScopeAndTestsArePaths(t *testing.T) {
	t.Parallel()
	ok := draft{Slug: "s", Statement: "s", Criteria: []draftCriterion{{New: true, Through: "greet", Example: "given Ada, greet says Hello, Ada"}}, Class: "C3", Scope: []string{"greeting.py", "web/a.spec.ts"}, NewTests: []string{"test_greeting.py"}}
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

// Code whose every criterion is left to the person is sent back on the full
// route as on the short: what code computes is judged by tests, and only
// how it looks or reads is the person's.
func TestCodeNoTestJudgesIsOnNoRoute(t *testing.T) {
	var d draft
	if err := json.Unmarshal([]byte(spec), &d); err != nil {
		t.Fatal(err)
	}
	for i := range d.Criteria {
		d.Criteria[i].Procedure = "human"
	}
	if said := strings.Join(d.problems(), "; "); !strings.Contains(said, "changes code (greet.go) and no criterion is judged by a test") {
		t.Errorf("a full specification of code no test judges is let through: %s", said)
	}
}

// A mend is laid over the last draft: the keys it names are taken whole,
// the rest stand as they were; the draft it is laid over is not changed by
// it, and a draft written whole again is the draft it says.
func TestAMendIsLaidOverTheLastDraft(t *testing.T) {
	t.Parallel()
	was := draft{Slug: "shout", Name: "Shout", Statement: "make it possible to shout", Class: "C2",
		Document: document{Summary: "It shouts.", Goals: []string{"a shout"}},
		Criteria: []draftCriterion{{Criterion: "Shouts", When: "a name", Then: "HELLO", Plan: "required", New: true, Procedure: "machine"}},
		Scope:    []string{"greet.go"}, NewTests: []string{"shout_test.go"}}
	was.Termination = append(was.Termination, struct {
		Condition string `json:"condition"`
		Action    string `json:"action"`
	}{"it cannot", "stop"})
	if c := was.clone(); !reflect.DeepEqual(c, was) {
		t.Fatalf("a draft does not come through whole:\n%+v\n%+v", c, was)
	}

	d := was.clone()
	if err := llm.JSON(`{"scope": ["greet.go", "loud.go"], "document": {"summary": "It shouts loudly."}}`, &d); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(d.Scope, []string{"greet.go", "loud.go"}) || d.Document.Summary != "It shouts loudly." {
		t.Errorf("the keys mended are not taken: %+v", d)
	}
	if d.Name != "Shout" || len(d.Criteria) != 1 || !reflect.DeepEqual(d.Document.Goals, []string{"a shout"}) || len(d.Termination) != 1 {
		t.Errorf("what the mend left out did not stand: %+v", d)
	}
	if !reflect.DeepEqual(was.Scope, []string{"greet.go"}) {
		t.Errorf("the draft mended over was changed: %v", was.Scope)
	}

	whole := was.clone()
	if err := llm.JSON(was.json(), &whole); err != nil || !reflect.DeepEqual(whole, was) {
		t.Errorf("a draft written whole again is not that draft (%v)", err)
	}
}

// A new test file that no criterion is judged by is refused with the
// specification: a unit writing it would serve nothing.
func TestANewTestFileJudgesSomething(t *testing.T) {
	t.Parallel()
	d := draft{NewTests: []string{"feed_test.go"}, Criteria: []draftCriterion{{Criterion: "It reads well", Procedure: "human", Plan: "required"}}}
	if !slices.ContainsFunc(d.problems(), func(p string) bool { return strings.Contains(p, "no criterion is judged_by_new_tests") }) {
		t.Errorf("a new test file no criterion is judged by was let stand: %v", d.problems())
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

// The author writes the short form unless the run asks for the full one,
// and each form's reviewer is told what that form holds.
func TestTheSpecificationIsShortUnlessAskedFull(t *testing.T) {
	short, full := (&Run{}).authorSystem(), (&Run{cfg: Config{FullSpec: true}}).authorSystem()
	if !strings.Contains(short, "The specification is short") || strings.Contains(short, `"interfaces"`) {
		t.Error("the short form asks for the design")
	}
	if !strings.Contains(full, `"interfaces"`) || !strings.Contains(full, `"success_metrics"`) {
		t.Error("the full form does not ask for every section")
	}
	for _, s := range []string{short, full} {
		if !strings.Contains(s, "Rules you must follow") || !strings.HasPrefix(s, "You state a change") {
			t.Error("a form lost the author's head or rules")
		}
	}
	if !strings.Contains(specReviewSystem, "Never ask for design") || strings.Contains(specReviewSystemFull, "Never ask for design") {
		t.Error("a reviewer was told the other form's measure")
	}
}

// A short specification needs a summary, flows and requirements, and no
// design.
func TestAShortSpecificationNeedsNoDesign(t *testing.T) {
	var d draft
	d.Document.Summary, d.Document.Flows, d.Document.Requirements = "s", []string{"f"}, []string{"FR-1 r"}
	for _, p := range d.problems() {
		if strings.Contains(p, "does not specify") {
			t.Errorf("a short specification was refused for its design: %s", p)
		}
	}
	d.Document.Flows = nil
	found := false
	for _, p := range d.problems() {
		found = found || strings.Contains(p, "does not specify")
	}
	if !found {
		t.Error("a specification with no flows was let stand")
	}
}

// Every specification's record excludes the new tests from the code's scope
// and names them as arbiters, so each reviewer is told how that reads: in
// the bench's short run it was all three of the reviews' blocking findings.
func TestASpecificationsReviewerIsToldHowTheRecordReads(t *testing.T) {
	for _, s := range []string{specReviewSystem, specReviewSystemFull} {
		if !strings.Contains(s, recordFrame) || !strings.Contains(recordFrame, "Excluded are the new tests") {
			t.Error("a reviewer is not told that the new tests are excluded from the code's scope")
		}
	}
}

// The author is told what the reviewer checks first of a specification:
// that each requirement and each edge case is judged, and that no threshold
// is broken by an edge case (bench, 12-02: two of three mends of a
// specification were exactly these).
func TestTheAuthorIsToldEveryRequirementIsJudged(t *testing.T) {
	for _, s := range []string{(&Run{}).authorSystem(), (&Run{cfg: Config{FullSpec: true}}).authorSystem()} {
		if !strings.Contains(s, "Every functional requirement, and every edge case that says what happens, is judged by at least one criterion") {
			t.Error("a form's author is not told every requirement is judged")
		}
	}
}

// A criterion new tests judge says what they call and a case of it; an
// author writes five at most; and the framework, not the author, adds the
// criterion that nothing else moves, once, last.
func TestACriterionIsOneConcreteCaseAndTheSuiteIsTheFrameworks(t *testing.T) {
	t.Parallel()
	d := draft{Slug: "s", Statement: "s", Class: "C3", Scope: []string{"greet.go"}, NewTests: []string{"greet_test.go"}}
	d.Document.Summary, d.Document.Flows, d.Document.Requirements = "s", []string{"f"}, []string{"r"}
	d.Criteria = []draftCriterion{{Criterion: "shouts", Plan: "required", New: true}}
	if why := d.problem(); !strings.Contains(why, `"through"`) {
		t.Errorf("a criterion with no entry and no case passed: %q", why)
	}
	d.Criteria[0].Through, d.Criteria[0].Example = "Shout", "given Ada, Shout returns HELLO, ADA"
	if why := d.problem(); why != "" {
		t.Fatalf("a concrete criterion was sent back: %s", why)
	}
	for range maxCriteria {
		d.Criteria = append(d.Criteria, d.Criteria[0])
	}
	if why := d.problem(); !strings.Contains(why, "more than 5") {
		t.Errorf("six criteria passed: %q", why)
	}
	judged := draft{Criteria: []draftCriterion{{Criterion: "shouts"}}}.judged()
	if len(judged) != 2 || judged[1].Criterion != suiteCriterion.Criterion {
		t.Errorf("judged by %+v, want the author's and the framework's last", judged)
	}
	if again := (draft{Criteria: judged}).judged(); len(again) != 2 {
		t.Errorf("the framework's criterion was added twice: %+v", again)
	}
}
