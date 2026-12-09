package harness

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/igannytskyi/iflow/internal/agent/llm"
)

// scripted answers each question with the next of its answers, and keeps
// every prompt it was handed.
type scripted struct {
	answers []string
	asked   *[]string
}

func (s scripted) Name() string { return "scripted" }
func (s scripted) Ask(_ context.Context, _, prompt string) (string, llm.Usage, error) {
	*s.asked = append(*s.asked, prompt)
	a := s.answers[len(*s.asked)-1]
	return a, llm.Usage{Input: 100, Output: 10, CostUSD: 0.01}, nil
}

// Each agent is a new question: the second is handed what the first wrote
// and what the check said, not a conversation, and nothing outside the
// scope is written.
func TestOneshotAsksAFreshAgentWhenTheCheckFails(t *testing.T) {
	ws := t.TempDir()
	var asked []string
	m := scripted{asked: &asked, answers: []string{
		"=== FILE: a.txt\nwrong\n=== END\n=== FILE: ../escape.txt\nx\n=== END\n=== SUMMARY: first try",
		"Here it is:\n=== FILE: a.txt\n```\nright\n```\n=== END\n=== SUMMARY: second try",
	}}
	check := []string{"sh", "-c", "grep -q right a.txt || { echo 'a.txt is not right'; exit 1; }"}
	var events []Event
	res, err := Oneshot{Model: m}.Run(context.Background(),
		Task{Workspace: ws, Goal: "make a.txt right", Scope: []string{"a.txt"}, Context: "# Pack\n\nsmall", Check: check},
		func(e Event) { events = append(events, e) })
	if err != nil {
		t.Fatal(err)
	}
	if res.Terminal != Candidate || res.Turns != 2 || res.Summary != "second try" {
		t.Fatalf("the run ended %+v", res)
	}
	if b, _ := os.ReadFile(filepath.Join(ws, "a.txt")); string(b) != "right\n" {
		t.Errorf("a.txt holds %q", b)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(ws), "escape.txt")); err == nil {
		t.Error("a file outside the scope was written")
	}
	second := asked[1]
	for _, want := range []string{"make a.txt right", "# Pack", "wrong", "a.txt is not right"} {
		if !strings.Contains(second, want) {
			t.Errorf("the second agent was not handed %q:\n%s", want, second)
		}
	}
	if strings.Contains(second, "first try") {
		t.Error("the second agent was handed the first one's words, a conversation")
	}
	refused := 0
	for _, e := range events {
		if e.Kind == Refused {
			refused++
		}
	}
	if refused != 1 || res.Usage.CostUSD != 0.02 {
		t.Errorf("refused %d, spent %v", refused, res.Usage.CostUSD)
	}
}

// named is a scripted model with a name of its own.
type named struct {
	scripted
	name string
}

func (n named) Name() string { return n.name }

// The last attempt goes to the stronger model when the cheap one's failed.
func TestTheLastAttemptGoesToTheStrongerModel(t *testing.T) {
	ws := t.TempDir()
	var cheapAsked, strongAsked []string
	wrong := "=== FILE: a.txt\nwrong\n=== END\n=== SUMMARY: tried"
	cheap := named{scripted{answers: []string{wrong, wrong}, asked: &cheapAsked}, "cheap"}
	strong := named{scripted{answers: []string{"=== FILE: a.txt\nright\n=== END\n=== SUMMARY: done"}, asked: &strongAsked}, "strong"}
	check := []string{"sh", "-c", "grep -q right a.txt"}
	res, err := Oneshot{Model: cheap, Stronger: strong, Attempts: 3}.Run(context.Background(),
		Task{Workspace: ws, Goal: "make a.txt right", Scope: []string{"a.txt"}, Check: check}, func(Event) {})
	if err != nil || res.Terminal != Candidate {
		t.Fatalf("%+v %v", res, err)
	}
	if len(cheapAsked) != 2 || len(strongAsked) != 1 {
		t.Errorf("the cheap model was asked %d times and the stronger %d", len(cheapAsked), len(strongAsked))
	}
}

// An existing file is changed by edits; a long one written whole and cut
// short is refused.
func TestAFileIsChangedByEditsAndALongOneCutShortIsRefused(t *testing.T) {
	ws := t.TempDir()
	long := strings.Repeat("line\n", 200) + "func Old() {}\n"
	if err := os.WriteFile(filepath.Join(ws, "big.go"), []byte(long), 0o644); err != nil {
		t.Fatal(err)
	}
	var asked []string
	m := scripted{asked: &asked, answers: []string{
		"=== FILE: big.go\nfunc New() {}\n=== END\n=== SUMMARY: rewrote it",
		"=== EDIT: big.go\n<<<<<<< SEARCH\nfunc Old() {}\n=======\nfunc New() {}\n>>>>>>> REPLACE\n=== END\n=== SUMMARY: edited",
	}}
	res, err := Oneshot{Model: m}.Run(context.Background(),
		Task{Workspace: ws, Goal: "rename Old to New", Scope: []string{"big.go"}, Check: []string{"sh", "-c", "grep -q 'func New' big.go && grep -c line big.go | grep -q 200"}},
		func(Event) {})
	if err != nil || res.Terminal != Candidate || len(asked) != 2 {
		t.Fatalf("%+v %v after %d answers", res, err, len(asked))
	}
	if !strings.Contains(asked[1], "lost more than half") {
		t.Errorf("the second agent was not told why the whole file was refused:\n%s", asked[1])
	}

}

// A file written whole with an edit's markers inside it is refused, and an
// edit copied with its indentation changed still lands.
func TestMarkersAreRefusedAndSpacingForgiven(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "a.go")
	if err := os.WriteFile(dst, []byte("package a\n\nfunc A() int {\n\treturn 1\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	whole := written{path: "a.go", content: "package a\n<<<<<<< SEARCH\nx\n=======\ny\n>>>>>>> REPLACE\n"}
	if err := whole.apply(dst); err == nil || !strings.Contains(err.Error(), "markers") {
		t.Errorf("a file holding markers was written: %v", err)
	}
	edit := written{path: "a.go", edits: [][2]string{{"    return 1", "\treturn 2"}}}
	if err := edit.apply(dst); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(dst); !strings.Contains(string(b), "\treturn 2") {
		t.Errorf("the edit did not land:\n%s", b)
	}
}

// An answer cut off in the middle of a file writes nothing of that file,
// and says why, so that the next attempt writes it in parts.
func TestAFileCutOffIsNotWritten(t *testing.T) {
	files, _ := parseFiles("=== FILE: a.go\npackage a\n\nfunc A() {\n=== FILE: b.go\npackage b\n=== END\n=== EDIT: c.go\n<<<<<<< SEARCH\nx\n")
	if len(files) != 3 || !files[0].cut || files[1].cut || !files[2].cut {
		t.Fatalf("parsed %+v", files)
	}
	dst := filepath.Join(t.TempDir(), "a.go")
	err := files[0].apply(dst)
	if err == nil || !strings.Contains(err.Error(), "cut off") {
		t.Fatalf("a file cut off was applied: %v", err)
	}
	if _, err := os.Stat(dst); err == nil {
		t.Error("a file cut off was written")
	}
	whole, _ := parseFiles("=== FILE: b.go\npackage b\n=== END\n=== EDIT: c.go\n<<<<<<< SEARCH\nx\n")
	if len(whole) != 2 || whole[0].cut || !whole[1].cut {
		t.Errorf("parsed %+v", whole)
	}
}

// A new file an answer stopped in the middle of is kept to its last whole
// line, not thrown away: the next attempt goes on from where it stops, with
// an edit, and what the unit could not finish is said to whoever comes
// after (the live feed run of 11-29: a test file of thousands of lines,
// cut at the most a model may write at once, was lost, and the agent after
// it began again from nothing).
func TestAFileCutOffIsKeptToGoOnFrom(t *testing.T) {
	ws := t.TempDir()
	var asked []string
	m := scripted{asked: &asked, answers: []string{
		"=== FILE: a.txt\none\ntwo\nthr",
		"=== EDIT: a.txt\n<<<<<<< SEARCH\ntwo\n=======\ntwo\nthree\n>>>>>>> REPLACE\n=== END\n=== SUMMARY: finished it",
	}}
	check := []string{"sh", "-c", "grep -q three a.txt"}
	res, err := Oneshot{Model: m, Attempts: 2}.Run(context.Background(),
		Task{Workspace: ws, Goal: "write a.txt", Scope: []string{"a.txt"}, Check: check}, func(Event) {})
	if err != nil {
		t.Fatal(err)
	}
	if res.Terminal != Candidate {
		t.Fatalf("the run ended %+v", res)
	}
	if b, _ := os.ReadFile(filepath.Join(ws, "a.txt")); string(b) != "one\ntwo\nthree\n" {
		t.Errorf("a.txt holds %q", b)
	}
	if !strings.Contains(asked[1], "cut off at line 2") {
		t.Errorf("the second attempt was not told where the file stops:\n%s", asked[1])
	}

	ws = t.TempDir()
	asked = nil
	m = scripted{asked: &asked, answers: []string{"=== FILE: a.txt\none\ntw"}}
	res, _ = Oneshot{Model: m, Attempts: 1}.Run(context.Background(),
		Task{Workspace: ws, Goal: "write a.txt", Scope: []string{"a.txt"}, Check: check}, func(Event) {})
	if res.Terminal == Candidate || !strings.Contains(res.Summary, "a.txt was cut off at line 1") {
		t.Errorf("what was not finished is not said to whoever comes after: %+v", res)
	}
}

// A unit whose work is to remove a file removes it: a one-shot answer
// deletes it with a line of its own, as it writes a file with a block.
func TestAOneshotAnswerDeletesAFile(t *testing.T) {
	t.Parallel()
	ws := t.TempDir()
	put(t, ws, "old_test.go", "package a\n")
	put(t, ws, "keep.go", "package a\n")
	var asked []string
	m := scripted{asked: &asked, answers: []string{"=== DELETE: old_test.go\n=== SUMMARY: removed the old tests"}}
	res, err := Oneshot{Model: m}.Run(context.Background(),
		Task{Workspace: ws, Goal: "remove old_test.go", Scope: []string{"old_test.go"}}, func(Event) {})
	if err != nil {
		t.Fatal(err)
	}
	if res.Terminal != Candidate || !gone(ws, "old_test.go") || gone(ws, "keep.go") {
		t.Fatalf("the run ended %+v; old_test.go gone: %v", res, gone(ws, "old_test.go"))
	}
}

// What a unit may not change it may not delete either.
func TestAOneshotAnswerDeletesNothingOutsideItsScope(t *testing.T) {
	t.Parallel()
	ws := t.TempDir()
	put(t, ws, "keep.go", "package a\n")
	var asked []string
	m := scripted{asked: &asked, answers: []string{"=== DELETE: keep.go\n=== SUMMARY: removed it", "=== DELETE: keep.go\n=== SUMMARY: removed it"}}
	_, err := Oneshot{Model: m}.Run(context.Background(),
		Task{Workspace: ws, Goal: "remove old_test.go", Scope: []string{"old_test.go"}}, func(Event) {})
	if err != nil {
		t.Fatal(err)
	}
	if gone(ws, "keep.go") {
		t.Fatal("a file outside the scope was deleted")
	}
}

// A check that runs out of the time it is given says so: the output it
// was cut off in reads as a failure nobody can find otherwise.
func TestACheckThatRunsOutOfTimeSaysSo(t *testing.T) {
	t.Parallel()
	ok, out := check(context.Background(), 200*time.Millisecond, t.TempDir(), []string{"sh", "-c", "echo ok one; sleep 5"})
	if ok || !strings.Contains(out, "was stopped after 200ms") || !strings.Contains(out, "did not finish") {
		t.Errorf("a check stopped by its bound said %v: %q", ok, out)
	}
	ok, out = check(context.Background(), 5*time.Second, t.TempDir(), []string{"sh", "-c", "echo FAIL; exit 1"})
	if ok || strings.Contains(out, "was stopped") {
		t.Errorf("a check that failed by itself was said stopped: %q", out)
	}
}

// A one-shot agent that cannot do its unit names the files why.
func TestAOneShotCannotNamesItsFiles(t *testing.T) {
	answer := "=== CANNOT: the hook lives in remote.go\n=== FILES: internal/ui/remote.go, `internal/ui/feed_test.go`\n"
	if why, ok := cannot(answer); !ok || why != "the hook lives in remote.go" {
		t.Errorf("cannot was not read: %q", why)
	}
	if got := cannotFiles(answer); len(got) != 2 || got[0] != "internal/ui/remote.go" || got[1] != "internal/ui/feed_test.go" {
		t.Errorf("the files were not read: %q", got)
	}
}

// A one-shot answer's tests are held before its code is checked: what is
// wrong with them is the next attempt's to mend, told why.
func TestAOneShotsTestsAreHeldBeforeItsCodeIsChecked(t *testing.T) {
	ws := t.TempDir()
	var asked []string
	m := scripted{asked: &asked, answers: []string{
		"=== FILE: a_test.txt\njudges a field\n=== END\n=== SUMMARY: first",
		"=== FILE: a_test.txt\njudges the outcome\n=== END\n=== SUMMARY: second",
	}}
	hold := func(context.Context) Held {
		if b, _ := os.ReadFile(filepath.Join(ws, "a_test.txt")); !strings.Contains(string(b), "outcome") {
			return Held{Why: "- [blocking] a_test.txt: it judges a field, not the outcome"}
		}
		return Held{Stand: true}
	}
	res, err := Oneshot{Model: m, Attempts: 2}.Run(context.Background(),
		Task{Workspace: ws, Goal: "g", Scope: []string{"a_test.txt"}, Check: []string{"true"}, HoldTests: hold}, func(Event) {})
	if err != nil {
		t.Fatal(err)
	}
	if res.Terminal != Candidate || res.Summary != "second" {
		t.Fatalf("the run ended %+v", res)
	}
	if len(asked) != 2 || !strings.Contains(asked[1], "judges a field, not the outcome") {
		t.Errorf("the second attempt was not told what was wrong with the tests: %q", asked)
	}
}
