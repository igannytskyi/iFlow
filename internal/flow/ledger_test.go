package flow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/igannytskyi/iflow/internal/estate"
	"github.com/igannytskyi/iflow/internal/method/meta"
)

// The ledger holds only as the tests unit wrote its tests: each test in it
// declared in a file of the unit, judging a criterion of the unit, once;
// every test the files declare in it; every criterion judged.
func TestTheLedgerIsHeldToWhatWasWritten(t *testing.T) {
	t.Parallel()
	ws := t.TempDir()
	src := "package greet\n\nimport \"testing\"\n\nfunc TestShout(t *testing.T) {}\n\nfunc TestWhisper(t *testing.T) {}\n\nfunc FuzzShout(f *testing.F) {}\n\nfunc TestHelper(n int) {}\n\nfunc helper(t *testing.T) {}\n"
	if err := os.WriteFile(filepath.Join(ws, "shout_test.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	u := unit{id: "WU-001-02", scope: []string{"shout_test.go"}, criteria: []string{"CR-001-01", "CR-001-02"}}
	whole := []ledgerEntry{
		{Test: "TestShout", File: "shout_test.go", Criterion: "CR-001-01"},
		{Test: "FuzzShout", File: "./shout_test.go", Criterion: "CR-001-01"},
		{Test: "TestWhisper", File: "shout_test.go", Criterion: "CR-001-02"},
	}
	got, breaks := ledgerOf(ws, "", u, whole)
	if len(breaks) > 0 || len(got) != 3 || got[1].File != "shout_test.go" || got[2].Unit != "WU-001-02" {
		t.Fatalf("a ledger that holds was refused: %v %+v", breaks, got)
	}
	for _, c := range []struct {
		entries []ledgerEntry
		want    string
	}{
		{whole[:2], "TestWhisper in shout_test.go is not in the ledger"},
		{whole[:2], "no test in the ledger judges CR-001-02"},
		{append(whole, ledgerEntry{Test: "TestLoud", File: "shout_test.go", Criterion: "CR-001-01"}), "shout_test.go does not declare a test TestLoud"},
		{append(whole, ledgerEntry{Test: "TestHelper", File: "shout_test.go", Criterion: "CR-001-01"}), "does not declare a test TestHelper"},
		{append(whole[:2:2], ledgerEntry{Test: "TestWhisper", File: "shout_test.go", Criterion: "CR-001-09"}), `"CR-001-09", which is not one of this unit's criteria`},
		{append(whole, ledgerEntry{Test: "TestShout", File: "shout_test.go", Criterion: "CR-001-02"}), "TestShout in shout_test.go is in the ledger twice"},
		{append(whole, ledgerEntry{Test: "TestShout", File: "greet.go", Criterion: "CR-001-01"}), "greet.go, which is not a file this unit writes"},
		{nil, "the ledger is empty"},
	} {
		if _, breaks := ledgerOf(ws, "", u, c.entries); !strings.Contains(strings.Join(breaks, "\n"), c.want) {
			t.Errorf("not said: %q; said: %q", c.want, breaks)
		}
	}
	if _, breaks := (&Run{}).readLedger(ws, u); len(breaks) != 1 || !strings.Contains(breaks[0], "there is no "+LedgerFile) {
		t.Errorf("a missing ledger was not said: %q", breaks)
	}
}

// A test the ledger names as its runner reports it — unittest's
// module.Class.test, pytest's file.py::Class::test — is the test its file
// declares by the last part of that name.
func TestALedgerMayNameATestAsItsRunnerDoes(t *testing.T) {
	t.Parallel()
	ws := t.TempDir()
	src := "import unittest\n\nclass FarewellTest(unittest.TestCase):\n    def test_names_the_person(self):\n        pass\n\n    def test_greets_the_world(self):\n        pass\n"
	if err := os.WriteFile(filepath.Join(ws, "test_farewell.py"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	u := unit{id: "WU-001-02", scope: []string{"test_farewell.py"}, criteria: []string{"CR-001-01", "CR-001-02"}}
	got, breaks := ledgerOf(ws, "", u, []ledgerEntry{
		{Test: "test_farewell.FarewellTest.test_names_the_person", File: "test_farewell.py", Criterion: "CR-001-01"},
		{Test: "test_farewell.py::FarewellTest::test_greets_the_world", File: "test_farewell.py", Criterion: "CR-001-02"},
	})
	if len(breaks) > 0 || len(got) != 2 || got[0].Test != "test_names_the_person" || got[1].Test != "test_greets_the_world" {
		t.Fatalf("a ledger naming tests as the runner does was refused: %v %+v", breaks, got)
	}
	if _, breaks := ledgerOf(ws, "", u, []ledgerEntry{{Test: "test_farewell.FarewellTest.test_missing", File: "test_farewell.py", Criterion: "CR-001-01"}}); !strings.Contains(strings.Join(breaks, "\n"), "does not declare a test test_farewell.FarewellTest.test_missing") {
		t.Errorf("a qualified name of no declared test was let stand: %v", breaks)
	}
}

// Each criterion stands by its own tests: one failing fails it and no
// other; one that new tests were to judge, with none in the ledger, is not
// met whatever else passed.
func TestEachCriterionStandsByItsOwnTests(t *testing.T) {
	t.Parallel()
	holds := map[string]bool{"CR-1": true, "CR-2": false}
	for _, c := range []struct {
		crit          string
		passed, byNew bool
		want          meta.VerdictOutcome
	}{
		{"CR-1", false, true, meta.Met},   // its tests passed, though another of its unit failed
		{"CR-2", true, true, meta.Failed}, // one of its tests failed, though the run's others passed
		{"CR-3", true, true, meta.Failed}, // new tests were to judge it; the ledger has none
		{"CR-4", true, false, meta.Met},   // judged by the suite, which passed
		{"CR-5", false, false, meta.Failed},
	} {
		if got, _ := verdictOn(c.crit, holds, c.passed, c.byNew); got != c.want {
			t.Errorf("%s: %s, want %s", c.crit, got, c.want)
		}
	}
}

// A code unit is given a file beyond its plan where the specification's
// scope holds it, nothing judges it, and no unit carried apart from it
// writes it.
func TestAUnitIsGivenWhatThePlanMissed(t *testing.T) {
	t.Parallel()
	r := &Run{spec: draft{Scope: []string{"internal/ui/"}, NewTests: []string{"internal/ui/feed_test.go"}}, units: []unit{
		{id: "C", scope: []string{"internal/ui/feed.go"}},
		{id: "T", scope: []string{"internal/ui/feed_test.go"}},
		{id: "A", scope: []string{"internal/ui/remote.go"}},
		{id: "B", scope: []string{"internal/ui/feed.go"}, reads: []string{"internal/ui/remote.go"}},
		{id: "D", scope: []string{"internal/ui/app.go"}},
		{id: "L", scope: []string{"internal/ui/view.go"}},
	}}
	for _, c := range []struct {
		unit int
		path string
		want string
	}{
		{3, "internal/ui/kit.go", ""},                         // nobody's: given
		{3, "internal/ui/remote.go", ""},                      // A's, which B waits for: given
		{3, "internal/ui/app.go", "D writes it"},              // D's, carried apart
		{3, "internal/ui/feed_test.go", "judges the change"},  // a test
		{3, "cmd/iflow/main.go", "outside the specification"}, // beyond the scope
	} {
		got := r.widen(c.unit, c.path)
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s given %s: %q, want %q", r.units[c.unit].id, c.path, got, c.want)
		}
	}
}

// A planner is handed Go as it is: a struct with its fields, an interface
// with its methods, a function with what it calls.
func TestThePlannerSeesFieldsMethodsAndCalls(t *testing.T) {
	t.Parallel()
	src := []byte("package model\n\ntype Model interface {\n\tName() string\n}\n\ntype UI struct {\n\trunOf func() int\n}\n\nfunc (o OpenAI) Stream(n int) error {\n\treq := o.body(n)\n\treturn send(req)\n}\n")
	got := estate.GoOutline(src)
	for _, want := range []string{"type Model interface", "    Name() string", "type UI struct", "    runOf func() int", "func (o OpenAI) Stream(n int) error   — calls o.body, send"} {
		if !strings.Contains(got, want) {
			t.Errorf("the outline lacks %q:\n%s", want, got)
		}
	}
}

// A unit may change the tests another unit wrote to judge the criteria, but
// not take one out; its own, and files holding no other's, are its own.
func TestATestAnotherUnitWroteIsKept(t *testing.T) {
	t.Parallel()
	r := &Run{ledger: []meta.TestRecord{{Test: "TestOther", File: "a_test.go", Unit: "WU-001-01"}, {Test: "TestMine", File: "b_test.go", Unit: "WU-001-02"}}}
	keep := r.keep("WU-001-02")
	for _, c := range []struct {
		rel, content string
		refused      bool
	}{
		{"a_test.go", "package a\n\nimport \"testing\"\n\nfunc TestOther(t *testing.T) { t.Log() }\n", false},
		{"a_test.go", "package a\n\nimport \"testing\"\n\nfunc TestProbe(t *testing.T) {}\n", true},
		{"b_test.go", "package a\n", false},
		{"c.go", "package a\n", false},
	} {
		if why := keep(c.rel, []byte(c.content)); (why != "") != c.refused {
			t.Errorf("%s: %q", c.rel, why)
		}
	}
	if why := keep("a_test.go", nil); !strings.Contains(why, "TestOther") {
		t.Errorf("deleting a_test.go: %q", why)
	}
	if why := (&Run{ledger: r.ledger}).keep("WU-001-01")("b_test.go", []byte("package a\n")); !strings.Contains(why, "TestMine") {
		t.Errorf("the other unit's tests were not kept from the first: %q", why)
	}
}

// A test the estate had before the change is kept: a unit that rewrites
// its file may change it, never leave it out — unless the specification
// names it, as what is to go.
func TestATestTheEstateHadIsKept(t *testing.T) {
	t.Parallel()
	repo := t.TempDir()
	had := "package a\n\nimport \"testing\"\n\nfunc TestStall(t *testing.T) {}\n\nfunc TestGone(t *testing.T) {}\n"
	if err := os.WriteFile(filepath.Join(repo, "a_test.go"), []byte(had), 0o644); err != nil {
		t.Fatal(err)
	}
	r := &Run{repo: repo, spec: draft{Criteria: []draftCriterion{{Criterion: "TestGone is taken out with what it judged"}}}}
	keep := r.keep("WU-001-01")
	rewritten := "package a\n\nimport \"testing\"\n\nfunc TestTurns(t *testing.T) {}\n"
	why := keep("a_test.go", []byte(rewritten))
	if !strings.Contains(why, "TestStall") {
		t.Errorf("a rewrite that left out the estate's TestStall was let through: %q", why)
	}
	if strings.Contains(why, "TestGone") {
		t.Errorf("TestGone, which the specification names, was kept: %q", why)
	}
	if why := keep("a_test.go", []byte(rewritten+"\nfunc TestStall(t *testing.T) { t.Log() }\n")); why != "" {
		t.Errorf("a rewrite that keeps the estate's test, changed: %q", why)
	}
	if why := keep("b_test.go", []byte(rewritten)); why != "" {
		t.Errorf("a new file: %q", why)
	}
}

// A test the file held before the change is the estate's: the ledger need
// not say which criterion it judges, and the unit may still list one it
// changed to judge a criterion.
func TestATestTheEstateHadNeedNotBeInTheLedger(t *testing.T) {
	t.Parallel()
	estate, ws := t.TempDir(), t.TempDir()
	was := "package greet\n\nimport \"testing\"\n\nfunc TestGreet(t *testing.T) {}\n"
	now := was + "\nfunc TestShout(t *testing.T) {}\n"
	if err := os.WriteFile(filepath.Join(estate, "greet_test.go"), []byte(was), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "greet_test.go"), []byte(now), 0o644); err != nil {
		t.Fatal(err)
	}
	u := unit{id: "WU-001-01", scope: []string{"greet_test.go"}, criteria: []string{"CR-001-01"}}
	shout := ledgerEntry{Test: "TestShout", File: "greet_test.go", Criterion: "CR-001-01"}
	if _, breaks := ledgerOf(ws, estate, u, []ledgerEntry{shout}); len(breaks) > 0 {
		t.Errorf("the estate's own test is asked of the ledger: %v", breaks)
	}
	greet := ledgerEntry{Test: "TestGreet", File: "greet_test.go", Criterion: "CR-001-01"}
	if got, breaks := ledgerOf(ws, estate, u, []ledgerEntry{shout, greet}); len(breaks) > 0 || len(got) != 2 {
		t.Errorf("a changed test of the estate's cannot be listed: %v", breaks)
	}
	if _, breaks := ledgerOf(ws, "", u, []ledgerEntry{shout}); !strings.Contains(strings.Join(breaks, "\n"), "TestGreet in greet_test.go is not in the ledger") {
		t.Errorf("with no estate, every test declared is still asked: %v", breaks)
	}
}
