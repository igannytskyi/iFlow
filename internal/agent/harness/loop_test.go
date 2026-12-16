package harness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/igannytskyi/iflow/internal/agent/llm"
	"github.com/igannytskyi/iflow/internal/tuning"
)

// chatting answers each turn with the next of its turns, and keeps every
// conversation it was sent.
type chatting struct {
	turns []llm.Message
	sent  *[][]llm.Message
}

func (c chatting) Name() string { return "chatting" }
func (c chatting) Chat(_ context.Context, msgs []llm.Message, _ []llm.Tool) (llm.Message, llm.Usage, error) {
	*c.sent = append(*c.sent, msgs)
	return c.turns[len(*c.sent)-1], llm.Usage{Input: 100, Output: 10, CostUSD: 0.01}, nil
}

func calling(name string, args map[string]string) llm.Message {
	b, _ := json.Marshal(args)
	var tc llm.ToolCall
	tc.ID, tc.Type = name+"-1", "function"
	tc.Function.Name, tc.Function.Arguments = name, string(b)
	return llm.Message{ToolCalls: []llm.ToolCall{tc}}
}

// An agent that says it is done while the check fails is told so and goes
// on; an edit copied with its spacing changed still lands; nothing outside
// the scope is written.
func TestTheLoopIsDoneWhenTheCheckPasses(t *testing.T) {
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "a.go"), []byte("package a\n\nfunc A() int {\n\treturn 1\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var sent [][]llm.Message
	m := chatting{sent: &sent, turns: []llm.Message{
		calling("write_file", map[string]string{"path": "b.go", "content": "x"}),
		{Content: "done"},
		calling("edit_file", map[string]string{"path": "a.go", "old": "  return 1", "new": "\treturn 2"}),
		{Content: "A returns 2 now."},
	}}
	check := []string{"sh", "-c", "grep -q 'return 2' a.go || { echo 'a.go:4: A must return 2'; exit 1; }"}
	res, err := Loop{Model: m}.Run(context.Background(), Task{Workspace: ws, Goal: "A returns 2", Scope: []string{"a.go"}, Check: check}, func(Event) {})
	if err != nil {
		t.Fatal(err)
	}
	if res.Terminal != Candidate || res.Summary != "A returns 2 now." || res.Turns != 4 {
		t.Fatalf("the run ended %+v", res)
	}
	if _, err := os.Stat(filepath.Join(ws, "b.go")); err == nil {
		t.Error("a file outside the scope was written")
	}
	told := sent[2][len(sent[2])-1]
	if told.Role != "user" || !strings.Contains(told.Content, "A must return 2") {
		t.Errorf("the agent was not told the check fails: %+v", told)
	}
}

// What the first rung cannot carry, the second carries from where the
// first left it, and the cost is the two together.
func TestTheLadderHandsOnWhatTheFirstCouldNotCarry(t *testing.T) {
	ws := t.TempDir()
	var asked []string
	first := Oneshot{Attempts: 1, Model: scripted{asked: &asked, answers: []string{"=== FILE: a.txt\nhalf\n=== END\n=== SUMMARY: tried"}}}
	var sent [][]llm.Message
	then := Loop{Model: chatting{sent: &sent, turns: []llm.Message{
		calling("edit_file", map[string]string{"path": "a.txt", "old": "half", "new": "whole"}),
		{Content: "finished"},
	}}}
	check := []string{"sh", "-c", "grep -q whole a.txt"}
	res, err := Ladder{First: first, Then: then}.Run(context.Background(), Task{Workspace: ws, Goal: "a.txt whole", Scope: []string{"a.txt"}, Check: check}, func(Event) {})
	if err != nil {
		t.Fatal(err)
	}
	if res.Terminal != Candidate || res.Turns != 3 || res.Usage.CostUSD < 0.029 {
		t.Fatalf("the run ended %+v", res)
	}
	if !strings.Contains(sent[0][1].Content, "Where the first attempt left it") {
		t.Error("the agent was not told where the first attempt left the unit")
	}
}

// Work left by an agent cut off from outside goes to the rung that can read
// it and run its tests, not to the one that writes it whole.
func TestTheLadderGoesOnFromWhatWasLeft(t *testing.T) {
	var asked []string
	var sent [][]llm.Message
	l := Ladder{First: Oneshot{Attempts: 1, Model: scripted{asked: &asked}},
		Then: Loop{Model: chatting{sent: &sent, turns: []llm.Message{{Content: "done"}}}}}
	res, err := l.Run(context.Background(), Task{Workspace: t.TempDir(), Goal: "g", Scope: []string{"a.txt"}, Resumed: true}, func(Event) {})
	if err != nil || res.Terminal != Candidate || len(asked) != 0 || len(sent) != 1 {
		t.Errorf("ended %+v, %v; the first rung was asked %d time(s), the second %d", res, err, len(asked), len(sent))
	}
}

func TestAnEditReplacesTextFoundOnce(t *testing.T) {
	for _, c := range []struct{ s, old, new, want, fails string }{
		{s: "a\nb\nc", old: "b", new: "B", want: "a\nB\nc"},
		{s: "a\n\tb\nc", old: "  b\n", new: "\tB", want: "a\n\tB\nc"},
		{s: "b\nb", old: "b", fails: "2 times"},
		{s: "a", old: "z", fails: "not found"},
	} {
		got, _, err := replaceOnce(c.s, c.old, c.new)
		switch {
		case c.fails != "" && (err == nil || !strings.Contains(err.Error(), c.fails)):
			t.Errorf("%q in %q: %v, want an error saying %q", c.old, c.s, err, c.fails)
		case c.fails == "" && (err != nil || got != c.want):
			t.Errorf("%q in %q gave %q, %v; want %q", c.old, c.s, got, err, c.want)
		}
	}
}

// Reading a file again after reading others is work; the same call three
// times in a row is a loop.
func TestALoopIsTheSameCallInARow(t *testing.T) {
	ws := t.TempDir()
	for _, f := range []string{"a.txt", "b.txt"} {
		if err := os.WriteFile(filepath.Join(ws, f), []byte(f), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	read := func(f string) llm.Message { return calling("read_file", map[string]string{"path": f}) }
	var sent [][]llm.Message
	m := chatting{sent: &sent, turns: []llm.Message{read("a.txt"), read("b.txt"), read("a.txt"), read("b.txt"), read("a.txt"), {Content: "read"}}}
	res, _ := Loop{Model: m}.Run(context.Background(), Task{Workspace: ws, Goal: "read", Scope: []string{"a.txt"}}, func(Event) {})
	if res.Terminal != Candidate {
		t.Errorf("reading files in turn was taken for a loop: %+v", res)
	}
	sent = nil
	m = chatting{sent: &sent, turns: []llm.Message{read("a.txt"), read("a.txt"), read("a.txt"), {Content: "read"}}}
	res, _ = Loop{Model: m}.Run(context.Background(), Task{Workspace: ws, Goal: "read", Scope: []string{"a.txt"}}, func(Event) {})
	if res.Terminal != Terminated {
		t.Errorf("the same call three times in a row was not stopped: %+v", res)
	}
}

// A check that passed is not run again while nothing has changed, and an
// agent that only asks for it again is done, not going round.
func TestACheckThatPassedIsNotRunAgain(t *testing.T) {
	check := calling("run_check", map[string]string{})
	for name, turns := range map[string][]llm.Message{
		"says it is done": {check, {Content: "done"}},
		"asks again":      {check, check, check},
	} {
		ws := t.TempDir()
		var sent [][]llm.Message
		res, _ := Loop{Model: chatting{sent: &sent, turns: turns}}.Run(context.Background(),
			Task{Workspace: ws, Goal: "g", Scope: []string{"a.go"}, Check: []string{"sh", "-c", "echo ran >> runs"}}, func(Event) {})
		if res.Terminal != Candidate {
			t.Errorf("%s: ended %s: %s", name, res.Terminal, res.Summary)
		}
		if b, _ := os.ReadFile(filepath.Join(ws, "runs")); string(b) != "ran\n" {
			t.Errorf("%s: the check ran %q", name, b)
		}
	}
	// Once a file has changed, what passed before says nothing.
	ws := t.TempDir()
	var sent [][]llm.Message
	res, _ := Loop{Model: chatting{sent: &sent, turns: []llm.Message{check,
		calling("write_file", map[string]string{"path": "a.go", "content": "package a\n"}), {Content: "done"}}}}.Run(context.Background(),
		Task{Workspace: ws, Goal: "g", Scope: []string{"a.go"}, Check: []string{"sh", "-c", "echo ran >> runs"}}, func(Event) {})
	if b, _ := os.ReadFile(filepath.Join(ws, "runs")); res.Terminal != Candidate || string(b) != "ran\nran\n" {
		t.Errorf("after a change: ended %s, the check ran %q", res.Terminal, b)
	}
}

// An agent finding out what a hard unit needs — thirty files, each read
// once — is not idle; it is stopped as idle only when it asks again what it
// asked already.
func TestALongFindingOutIsNotIdling(t *testing.T) {
	ws := t.TempDir()
	var turns []llm.Message
	for i := range 30 {
		f := fmt.Sprintf("f%02d.txt", i)
		if err := os.WriteFile(filepath.Join(ws, f), []byte(f), 0o644); err != nil {
			t.Fatal(err)
		}
		turns = append(turns, calling("read_file", map[string]string{"path": f}))
	}
	turns = append(turns, llm.Message{Content: "read them all"})
	var sent [][]llm.Message
	res, _ := Loop{Model: chatting{sent: &sent, turns: turns}}.Run(context.Background(), Task{Workspace: ws, Goal: "g", Scope: []string{"out.txt"}, BudgetUSD: 2}, func(Event) {})
	if res.Terminal != Candidate {
		t.Errorf("an agent reading thirty different files was stopped: %+v", res)
	}
}

// An agent is held to its progress, not its steps: one that spends a
// quarter of its budget without changing anything is stopped — told first,
// at half that — whatever number of steps that took.
func TestSpendingWithoutProgressHasAnEnd(t *testing.T) {
	ws := t.TempDir()
	var turns []llm.Message
	for i := range 40 {
		f := fmt.Sprintf("f%02d.txt", i)
		if err := os.WriteFile(filepath.Join(ws, f), []byte(f), 0o644); err != nil {
			t.Fatal(err)
		}
		turns = append(turns, calling("read_file", map[string]string{"path": f}))
	}
	var sent [][]llm.Message
	// Each turn costs $0.01; a budget of $0.20 allows $0.05 without progress.
	res, _ := Loop{Model: chatting{sent: &sent, turns: turns}}.Run(context.Background(), Task{Workspace: ws, Goal: "g", Scope: []string{"out.txt"}, BudgetUSD: 0.20}, func(Event) {})
	if res.Terminal != Exhausted || !strings.Contains(res.Summary, "since it last changed anything") || res.Turns > 6 {
		t.Errorf("an agent spending without progress ended %s after %d turns: %s", res.Terminal, res.Turns, res.Summary)
	}
	told := slices.ContainsFunc(sent[len(sent)-1], func(m llm.Message) bool { return m.Role == "user" && strings.Contains(m.Content, "read enough") })
	if !told {
		t.Error("it was not told it had read enough before it was stopped")
	}
}

// However little it spends, an agent working on without changing anything
// is told so at half the time it may, and stopped at that time.
func TestTimeWithoutProgressHasAnEnd(t *testing.T) {
	ws := t.TempDir()
	var turns []llm.Message
	for i := range 40 {
		f := fmt.Sprintf("f%02d.txt", i)
		if err := os.WriteFile(filepath.Join(ws, f), []byte(f), 0o644); err != nil {
			t.Fatal(err)
		}
		turns = append(turns, calling("read_file", map[string]string{"path": f}))
	}
	// Each step the loop asks the time, three minutes have gone by.
	now, was := time.Now(), clock
	clock = func() time.Time { now = now.Add(3 * time.Minute); return now }
	t.Cleanup(func() { clock = was })
	var sent [][]llm.Message
	res, _ := Loop{Model: chatting{sent: &sent, turns: turns}}.Run(context.Background(), Task{Workspace: ws, Goal: "g", Scope: []string{"out.txt"}, BudgetUSD: 1000}, func(Event) {})
	if res.Terminal != Exhausted || !strings.Contains(res.Summary, "no progress for 15m") || res.Turns > 8 {
		t.Errorf("an agent working without progress ended %s after %d turns: %s", res.Terminal, res.Turns, res.Summary)
	}
	told := slices.ContainsFunc(sent[len(sent)-1], func(m llm.Message) bool { return m.Role == "user" && strings.Contains(m.Content, "read enough") })
	if !told {
		t.Error("it was not told it had read enough before it was stopped")
	}
}

// An agent that only reads is told it has read enough, then stopped.
func TestAnAgentThatOnlyReadsIsStopped(t *testing.T) {
	ws := t.TempDir()
	for _, f := range []string{"a.txt", "b.txt"} {
		if err := os.WriteFile(filepath.Join(ws, f), []byte(f), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var turns []llm.Message
	for i := range tuning.Default().Agent.IdleStop + 5 {
		turns = append(turns, calling("read_file", map[string]string{"path": []string{"a.txt", "b.txt"}[i%2]}))
	}
	var sent [][]llm.Message
	res, _ := Loop{Model: chatting{sent: &sent, turns: turns}}.Run(context.Background(), Task{Workspace: ws, Goal: "g", Scope: []string{"a.txt"}}, func(Event) {})
	if res.Terminal != Exhausted || !strings.Contains(res.Summary, "without changing anything") {
		t.Fatalf("ended %+v", res)
	}
	told := false
	for _, m := range sent[len(sent)-1] {
		if m.Role == "user" && strings.Contains(m.Content, "read enough") {
			told = true
		}
	}
	if !told {
		t.Error("the agent was never told it had read enough")
	}
}

// A long file answers with its outline; a range answers its lines; the
// same lines read again a step later, unchanged, are not handed over again.
func TestReadingIsSparing(t *testing.T) {
	var b strings.Builder
	b.WriteString("package a\n\n")
	for i := range 300 {
		fmt.Fprintf(&b, "func F%d() {}\n", i)
	}
	w := &workspace{bounds: tuning.Default().Agent, dir: t.TempDir()}
	outline := w.read("a.go", b.String(), 0, 0)
	if !strings.Contains(outline, "outline") || !strings.Contains(outline, "func F250()") || strings.Count(outline, "\n") > 310 {
		t.Errorf("no outline:\n%.300s", outline)
	}
	w.calls = 1
	part := w.read("a.go", b.String(), 10, 12)
	if !strings.Contains(part, "   10  func F7()") || strings.Count(part, "\n") > 4 {
		t.Errorf("the range read %q", part)
	}
	w.calls = 2
	if again := w.read("a.go", b.String(), 10, 12); !strings.Contains(again, "unchanged") {
		t.Errorf("read again: %q", again)
	}
	w.calls = 20
	if later := w.read("a.go", b.String(), 10, 12); strings.Contains(later, "unchanged") {
		t.Error("lines read long ago, cut from the conversation since, were withheld")
	}
}

// An agent stops when it has read the most a unit may.
func TestAnAgentReadsNoMoreThanItMay(t *testing.T) {
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	var turns []llm.Message
	for range 10 {
		turns = append(turns, calling("list_dir", map[string]string{"path": "."}), calling("read_file", map[string]string{"path": "a.txt"}))
	}
	var sent [][]llm.Message
	res, _ := Loop{Model: chatting{sent: &sent, turns: turns}}.Run(context.Background(), Task{Workspace: ws, Goal: "g", Scope: []string{"a.txt"}, MaxRead: 350}, func(Event) {})
	if res.Terminal != Exhausted || !strings.Contains(res.Summary, "tokens") || res.Turns > 4 {
		t.Errorf("ended %+v", res)
	}
}

// What the estate says is sent whole for the agent's first turns, then as
// What an agent was handed stays with it in every turn, whole — so that it
// never reads again what it was given — and the files it changes are sent
// as they stand now, not as they were handed.
func TestWhatWasHandedStaysWhole(t *testing.T) {
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "a.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	held := "# Must pass after you\n\n" + strings.Repeat("// a line of the tests\n", 200) + "# Used from elsewhere\n\nA()\n"
	whole := "# May change: a.go\n\npackage a (as it was)\n" + held
	var sent [][]llm.Message
	m := chatting{sent: &sent, turns: []llm.Message{
		calling("edit_file", map[string]string{"path": "a.go", "old": "package a", "new": "package a // changed"}),
		calling("list_dir", map[string]string{"path": "."}),
		calling("search", map[string]string{"pattern": "package"}),
		{Content: "done"},
	}}
	if _, err := (Loop{Model: m}).Run(context.Background(), Task{Workspace: ws, Goal: "the unit", Scope: []string{"a.go"}, Context: whole, Held: held}, func(Event) {}); err != nil {
		t.Fatal(err)
	}
	later := sent[len(sent)-1][1].Content
	for _, want := range []string{"a line of the tests", "# Used from elsewhere\n\nA()", "the unit", "package a // changed"} {
		if !strings.Contains(later, want) {
			t.Errorf("a later turn lost %q", want)
		}
	}
	if strings.Contains(later, "(as it was)") {
		t.Error("a later turn was sent the file it changes as it was handed, not as it stands")
	}
}

// The first rung sees only what it was handed, so its "cannot" is put to
// the agent, which reads the estate and decides.
func TestTheLadderPutsTheFirstRungsCannotToTheAgent(t *testing.T) {
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "a.txt"), []byte("half"), 0o644); err != nil {
		t.Fatal(err)
	}
	var asked []string
	first := Oneshot{Attempts: 1, Model: scripted{asked: &asked, answers: []string{"=== CANNOT: the helper it relies on was not shown"}}}
	var sent [][]llm.Message
	then := Loop{Model: chatting{sent: &sent, turns: []llm.Message{
		calling("edit_file", map[string]string{"path": "a.txt", "old": "half", "new": "whole"}),
		{Content: "finished"},
	}}}
	check := []string{"sh", "-c", "grep -q whole a.txt"}
	res, err := Ladder{First: first, Then: then}.Run(context.Background(), Task{Workspace: ws, Goal: "a.txt whole", Scope: []string{"a.txt"}, Check: check}, func(Event) {})
	if err != nil {
		t.Fatal(err)
	}
	if res.Terminal != Candidate {
		t.Fatalf("the first rung's cannot ended the unit: %+v", res)
	}
	if !strings.Contains(sent[0][1].Content, "the helper it relies on was not shown") {
		t.Error("the agent was not told what the first rung said")
	}
}

// An edit answers with the lines around it and with whether the code still
// builds, so that a mistake is seen one step after it is made.
func TestAnEditSaysWhetherTheCodeBuilds(t *testing.T) {
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "a.go"), []byte("package a\n\nfunc A() int {\n\treturn 1\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	quick := func(files []string) []string {
		return []string{"sh", "-c", "grep -q 'return 1' a.go || { echo 'a.go:4:9: undefined: two'; exit 1; }"}
	}
	w := &workspace{bounds: tuning.Default().Agent, dir: ws, scope: []string{"a.go"}, quick: quick, ctx: context.Background()}
	edit, _ := lookup("edit_file")
	out, err := edit.run(w, map[string]string{"path": "a.go", "old": "return 1", "new": "return two"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "4  \treturn two") || !strings.Contains(out, "a.go:4:9: undefined: two") {
		t.Errorf("the edit did not say where it is and that it does not build:\n%s", out)
	}
	out, _ = edit.run(w, map[string]string{"path": "a.go", "old": "return two", "new": "return 1"})
	if !strings.Contains(out, "it builds") {
		t.Errorf("the edit did not say it builds: %s", out)
	}
}

// A write is judged by the language's server where there is one, and by
// the build where the server cannot be asked.
func TestAWriteIsJudgedByTheLanguageServerFirst(t *testing.T) {
	t.Parallel()
	ws := t.TempDir()
	built := false
	quick := func([]string) []string {
		built = true
		return []string{"true"}
	}
	var asked []string
	serverSays := func(_ context.Context, files []string) (bool, string, error) {
		asked = append(asked, files...)
		return false, "a.go:1:9: undefined: two", nil
	}
	w := &workspace{bounds: tuning.Default().Agent, dir: ws, scope: []string{"a.go"}, quick: quick, diagnose: serverSays, ctx: context.Background()}
	if out := w.builds("a.go"); !strings.Contains(out, "a.go:1:9: undefined: two") || built || !slices.Equal(asked, []string{"a.go"}) {
		t.Errorf("builds(a.go) with a server = %q, built %v, asked %v; want the server's error, and no build", out, built, asked)
	}
	w.diagnose = func(context.Context, []string) (bool, string, error) { return false, "", errors.New("no server") }
	if out := w.builds("a.go"); !strings.Contains(out, "it builds") || !built {
		t.Errorf("builds(a.go) with a server that cannot be asked = %q, built %v; want the build's answer", out, built)
	}
}

// A long output keeps how it began and ended and every line that says what
// failed, the cause of a panic in its middle among them.
func TestALongOutputKeepsWhatFailed(t *testing.T) {
	var b strings.Builder
	for i := range 100 {
		fmt.Fprintf(&b, "ok  \tpkg/%d\t0.1s\n", i)
	}
	b.WriteString("panic: runtime error: invalid memory address or nil pointer dereference\n")
	for i := range 100 {
		fmt.Fprintf(&b, "ok  \tmore/%d\t0.1s\n", i)
	}
	got := condense(b.String(), tuning.Default().Agent)
	if !strings.Contains(got, "panic: runtime error") || !strings.Contains(got, "pkg/0\t") || !strings.Contains(got, "more/99") || strings.Count(got, "\n") > 80 {
		t.Errorf("condensed:\n%s", got)
	}
}

// Arguments sent almost as JSON are mended; a missing file is answered
// with the names nearest it.
func TestAlmostJSONAndNearNames(t *testing.T) {
	for in, want := range map[string]string{
		"```json\n{\"path\": \"a.go\",}\n```": `{"path": "a.go"}`,
		`"{\"path\":\"a.go\"}"`:               `{"path":"a.go"}`,
		`{"path":"a.go"}`:                     `{"path":"a.go"}`,
	} {
		if got := repairArgs(in); got != want {
			t.Errorf("repairArgs(%q) = %q, want %q", in, got, want)
		}
	}
	ws := t.TempDir()
	if err := os.MkdirAll(filepath.Join(ws, "internal", "ui"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "internal", "ui", "settings.go"), []byte("package ui\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	read, _ := lookup("read_file")
	_, err := read.run(&workspace{bounds: tuning.Default().Agent, dir: ws}, map[string]string{"path": "ui/settings.go"})
	if err == nil || !strings.Contains(err.Error(), "internal/ui/settings.go") {
		t.Errorf("a missing file was not answered with the near name: %v", err)
	}
}

// Some tests are run by name, each said to pass or fail.
func TestSomeTestsAreRunByName(t *testing.T) {
	ws := t.TempDir()
	var ran []string
	w := &workspace{bounds: tuning.Default().Agent, dir: ws, ctx: context.Background(), focus: func(pattern, path string) []string {
		ran = []string{pattern, path}
		return []string{"sh", "-c", "echo '--- FAIL: TestX'; exit 1"}
	}}
	tests, _ := lookup("run_tests")
	out, err := tests.run(w, map[string]string{"pattern": "TestX", "path": "."})
	if err != nil || !strings.HasPrefix(out, "failed") || !strings.Contains(out, "--- FAIL: TestX") || ran[0] != "TestX" {
		t.Errorf("run_tests answered %q, %v; ran %v", out, err, ran)
	}
}

// What a first rung says cannot be done stands when the agent after it
// neither does the unit nor shows it wrong.
func TestAFirstRungsCannotStandsUnlessShownWrong(t *testing.T) {
	ws := t.TempDir()
	var asked []string
	first := Oneshot{Attempts: 1, Model: scripted{asked: &asked, answers: []string{"=== CANNOT: the tests in a_test.go do not build"}}}
	var turns []llm.Message
	for i := range 16 { // going round: two calls, again and again
		turns = append(turns, calling("list_dir", map[string]string{"path": []string{".", "./."}[i%2]}))
	}
	var sent [][]llm.Message
	then := Loop{Model: chatting{sent: &sent, turns: turns}}
	res, _ := Ladder{First: first, Then: then}.Run(context.Background(), Task{Workspace: ws, Goal: "g", Scope: []string{"a.go"}, Check: []string{"false"}}, func(Event) {})
	if res.Terminal != FailedTask || !strings.Contains(res.Summary, "a_test.go") {
		t.Errorf("the unit ended %s: %s", res.Terminal, res.Summary)
	}
}

// An agent told it has read enough is shown where the check fails.
func TestANudgeNamesWhereTheCheckFails(t *testing.T) {
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "a.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	turns := []llm.Message{calling("run_check", map[string]string{})}
	for i := range 9 { // going round: two calls, again and again
		turns = append(turns, calling("list_dir", map[string]string{"path": []string{".", "./."}[i%2]}))
	}
	turns = append(turns, llm.Message{Content: "stop"}, llm.Message{Content: "stop"}, llm.Message{Content: "stop"})
	var sent [][]llm.Message
	check := []string{"sh", "-c", "echo 'a.go:3:10: cannot use box(...) (value of func type W) as D value'; exit 1"}
	_, _ = Loop{Model: chatting{sent: &sent, turns: turns}}.Run(context.Background(), Task{Workspace: ws, Goal: "g", Scope: []string{"a.go"}, Check: check}, func(Event) {})
	for _, msgs := range sent {
		if last := msgs[len(msgs)-1]; last.Role == "user" && strings.Contains(last.Content, "read enough") {
			if !strings.Contains(last.Content, "a.go:3:10: cannot use box") {
				t.Errorf("the nudge did not say where the check fails:\n%s", last.Content)
			}
			return
		}
	}
	t.Error("no nudge was sent")
}

// An agent finding out — reading what it has not read, running a test it
// has not run — is not stopped as idle, however many steps that takes.
func TestFindingOutIsNotIdling(t *testing.T) {
	ws := t.TempDir()
	var turns []llm.Message
	for i := range 13 {
		turns = append(turns, calling("list_dir", map[string]string{"path": "." + strings.Repeat("/.", i)}))
	}
	turns = append(turns, llm.Message{Content: "nothing to change"})
	var sent [][]llm.Message
	res, _ := Loop{Model: chatting{sent: &sent, turns: turns}}.Run(context.Background(), Task{Workspace: ws, Goal: "g", Scope: []string{"a.go"}}, func(Event) {})
	if res.Terminal != Candidate {
		t.Errorf("an agent reading thirteen new things was stopped: %s %s", res.Terminal, res.Summary)
	}
}

// The fast check runs first; while it fails, the whole check is not run,
// nor is its failure judged to be anyone's but the change's.
func TestTheFastCheckRunsFirst(t *testing.T) {
	ws := t.TempDir()
	judged := 0
	w := &workspace{bounds: tuning.Default().Agent, dir: ws, ctx: context.Background(),
		first: func() []string { return []string{"sh", "-c", "echo the change test fails; exit 1"} },
		judge: func(ok bool, _ string) (bool, string) { judged++; return ok, "" },
		check: []string{"sh", "-c", "touch whole-ran; exit 0"}}
	ok, out, _ := w.run()
	if ok || !strings.Contains(out, "the change") {
		t.Errorf("the fast check's failure was not said: %v %q", ok, out)
	}
	if _, err := os.Stat(filepath.Join(ws, "whole-ran")); err == nil {
		t.Error("the whole check ran while the fast one failed")
	}
	if judged != 0 {
		t.Error("the change's own failure was asked whether it is the estate's")
	}
	w.first = func() []string { return []string{"true"} }
	if ok, _, _ := w.run(); !ok {
		t.Error("the whole check did not decide once the fast one passed")
	}
	if _, err := os.Stat(filepath.Join(ws, "whole-ran")); err != nil {
		t.Error("the whole check did not run once the fast one passed")
	}
}

// A paid agent reading on without changing anything is told so when it has
// read ReadNudge times, and again at ReadStop, before its time runs out.
func TestAPaidAgentReadingOnIsToldTwice(t *testing.T) {
	ws := t.TempDir()
	var turns []llm.Message
	for i := range 55 {
		turns = append(turns, calling("list_dir", map[string]string{"path": "." + strings.Repeat("/.", i)}))
	}
	turns = append(turns, llm.Message{Content: "nothing to change"})
	var sent [][]llm.Message
	_, _ = Loop{Model: chatting{sent: &sent, turns: turns}}.Run(context.Background(), Task{Workspace: ws, Goal: "g", Scope: []string{"a.go"}, BudgetUSD: 100}, func(Event) {})
	told := 0
	for _, m := range sent[len(sent)-1] {
		if m.Role == "user" && strings.Contains(m.Content, "read enough") {
			told++
		}
	}
	if told != 2 {
		t.Errorf("told %d times to act", told)
	}
}

// A write that takes out what the unit must keep is undone and refused,
// whichever tool made it; one that keeps it is written.
func TestAWriteTakingOutAKeptTestIsUndone(t *testing.T) {
	ws := t.TempDir()
	kept := "package a\n\nfunc TestKept(t *testing.T) {}\n"
	if err := os.WriteFile(filepath.Join(ws, "a_test.go"), []byte(kept), 0o644); err != nil {
		t.Fatal(err)
	}
	keep := func(rel string, content []byte) string {
		if rel == "a_test.go" && !strings.Contains(string(content), "TestKept") {
			return "a_test.go would no longer hold TestKept"
		}
		return ""
	}
	turns := []llm.Message{
		calling("write_file", map[string]string{"path": "a_test.go", "content": "package a\n\nfunc TestProbe(t *testing.T) {}\n"}),
		calling("delete_file", map[string]string{"path": "a_test.go"}),
		calling("edit_file", map[string]string{"path": "a_test.go", "old": "TestKept", "new": "TestOther"}),
		calling("edit_file", map[string]string{"path": "a_test.go", "old": "{}", "new": "{ t.Log() }"}),
		{Content: "done"},
	}
	var sent [][]llm.Message
	_, _ = Loop{Model: chatting{sent: &sent, turns: turns}}.Run(context.Background(), Task{Workspace: ws, Goal: "g", Scope: []string{"a_test.go"}, Keep: keep}, func(Event) {})
	refused := 0
	for _, m := range sent[len(sent)-1] {
		if m.Role == "tool" && strings.Contains(m.Content, "would no longer hold TestKept") {
			refused++
		}
	}
	b, _ := os.ReadFile(filepath.Join(ws, "a_test.go"))
	if refused != 3 || string(b) != "package a\n\nfunc TestKept(t *testing.T) { t.Log() }\n" {
		t.Errorf("refused %d writes; the file holds:\n%s", refused, b)
	}
}

// The files a unit may change are in every turn as they stand, never cut:
// whole while they fit, by their top-level lines past that; a file not yet
// written is not shown.
func TestTheFilesAUnitChangesAreAlwaysInView(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "feed.go"), []byte("package ui\n\nfunc feed() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	long := "package ui\n\nfunc long() {\n" + strings.Repeat("\tx := 1\n", 20000) + "}\n"
	if err := os.WriteFile(filepath.Join(dir, "long.go"), []byte(long), 0o644); err != nil {
		t.Fatal(err)
	}
	got := yours(dir, []string{"feed.go", "long.go", "new.go"}, 12000)
	if !strings.Contains(got, "func feed() {}") || !strings.Contains(got, "3: func long() {") || strings.Contains(got, "x := 1") || strings.Contains(got, "new.go") {
		t.Errorf("not the files as they stand, within the bound:\n%.600s", got)
	}
	if yours(dir, []string{"new.go"}, 12000) != "" {
		t.Error("a file not yet written was shown")
	}
}

// What an agent read stays whole while the turn fits its bound: it is cut,
// oldest first, only as far as the turn does not fit.
func TestOldAnswersAreCutOnlyBeyondTheTurnsBound(t *testing.T) {
	answer := strings.Repeat("x", 4*8_000) // about 8k tokens
	msgs := []llm.Message{{Role: "system", Content: "s"}, {Role: "user", Content: "u"}}
	for range 8 {
		msgs = append(msgs, llm.Message{Role: "assistant", Content: "a"}, llm.Message{Role: "tool", Content: answer})
	}
	for _, m := range compact(msgs, tuning.Default().Agent.TurnTokens, tuning.Default().Agent.KeepWhole) {
		if strings.Contains(m.Content, "[cut:") {
			t.Fatal("an answer was cut from a turn of about 64k tokens")
		}
	}
	for range 8 {
		msgs = append(msgs, llm.Message{Role: "assistant", Content: "a"}, llm.Message{Role: "tool", Content: answer})
	}
	sent, size, cut := compact(msgs, tuning.Default().Agent.TurnTokens, tuning.Default().Agent.KeepWhole), 0, 0
	for i, m := range sent {
		size += tokens(m.Content)
		if strings.Contains(m.Content, "[cut:") {
			cut++
			if i > 2+2*cut {
				t.Errorf("answer %d was cut before an older one", i)
			}
		}
	}
	if size > tuning.Default().Agent.TurnTokens || cut == 0 || cut > 5 {
		t.Errorf("a turn of about 128k tokens came to %d, with %d answers cut", size, cut)
	}
}

// An agent whose tests are held before its code is not done until they
// are: it is told so, tests_written answers what to mend, and once they
// stand it is done.
func TestAnAgentIsNotDoneUntilItsTestsAreHeld(t *testing.T) {
	ws := t.TempDir()
	var sent [][]llm.Message
	m := chatting{sent: &sent, turns: []llm.Message{
		{Content: "done"},
		calling("tests_written", nil),
		calling("write_file", map[string]string{"path": "a_test.txt", "content": "judges the outcome"}),
		calling("tests_written", nil),
		{Content: "done now"},
	}}
	asked := 0
	hold := func(context.Context) Held {
		asked++
		if b, _ := os.ReadFile(filepath.Join(ws, "a_test.txt")); string(b) != "judges the outcome" {
			return Held{Why: "- [blocking] a_test.txt: it judges a field, not the outcome"}
		}
		return Held{Stand: true}
	}
	res, err := Loop{Model: m}.Run(context.Background(), Task{Workspace: ws, Goal: "g", Scope: []string{"a_test.txt"}, HoldTests: hold}, func(Event) {})
	if err != nil {
		t.Fatal(err)
	}
	if res.Terminal != Candidate || res.Summary != "done now" || asked != 2 {
		t.Fatalf("the run ended %+v, its tests asked to be held %d times", res, asked)
	}
	if told := sent[1][len(sent[1])-1]; told.Role != "user" || !strings.Contains(told.Content, "tests_written") {
		t.Errorf("an agent done before its tests were held was not told so: %+v", told)
	}
	if got := sent[2][len(sent[2])-1]; !strings.Contains(got.Content, "judges a field") {
		t.Errorf("tests_written did not answer what to mend: %q", got.Content)
	}
	if got := sent[4][len(sent[4])-1]; !strings.Contains(got.Content, "they stand") {
		t.Errorf("tests_written did not answer that they stand: %q", got.Content)
	}
}
