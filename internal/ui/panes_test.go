package ui

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"gioui.org/io/key"
	"gioui.org/layout"

	"github.com/igannytskyi/iflow/internal/artifact"
	"github.com/igannytskyi/iflow/internal/flow"
	"github.com/igannytskyi/iflow/internal/harness"
	"github.com/igannytskyi/iflow/internal/workspace"
)

// A pane is split into two, the new one showing what no pane shows yet;
// maximised, it is shown alone, and again as it stood; closed, its
// neighbour takes its room; the last pane is not closed.
func TestPanesSplitMaximiseAndClose(t *testing.T) {
	t.Parallel()
	ps := &panes{}
	ps.root = ps.leaf(panePath)
	first := ps.root.pane.id

	ps.split(first, layout.Horizontal)
	kinds := func() []paneKind {
		var out []paneKind
		for _, p := range ps.root.leaves() {
			out = append(out, p.kind)
		}
		return out
	}
	if got := kinds(); !slices.Equal(got, []paneKind{panePath, paneSpec}) || ps.root.axis != layout.Horizontal {
		t.Fatalf("split into %v, %v", got, ps.root.axis)
	}
	second := ps.root.leaves()[1].id
	ps.split(second, layout.Vertical)
	if got := kinds(); !slices.Equal(got, []paneKind{panePath, paneSpec, paneAgent}) {
		t.Fatalf("split again into %v", got)
	}

	ps.maximise(second)
	if ps.maxed == nil || ps.maxed.id != second {
		t.Fatal("a pane maximised is not shown alone")
	}
	ps.maximise(second)
	if ps.maxed != nil {
		t.Fatal("a maximised pane maximised again is not restored")
	}

	ps.close(second)
	if got := kinds(); !slices.Equal(got, []paneKind{panePath, paneAgent}) {
		t.Fatalf("closed, the panes are %v", got)
	}
	ps.close(ps.root.leaves()[1].id)
	ps.close(first)
	if got := kinds(); !slices.Equal(got, []paneKind{panePath}) {
		t.Errorf("the last pane was closed: %v", got)
	}
}

// A pane's title offers every kind, and a click on one, given as the
// person's, shows it there; split, maximise and close are its own
// controls, and each task keeps its panes.
func TestAPaneIsSwitchedAndSplitFromItsTitle(t *testing.T) {
	u := testUI(t, nil, exampleDir(t))
	p := u.cur
	holding(p, executing(map[string][]harness.Event{"WU-001-02": {{Kind: harness.Said, Detail: "reading"}}}))
	draw(u)
	ps := u.panesOf(p)
	path := paneShowing(t, u, p, panePath)
	key := paneKey(p, path)
	for _, k := range paneKinds {
		if u.clicks[key+"kind/"+string(k)] == nil {
			t.Errorf("the title does not offer %s", k)
		}
	}
	u.clicks.of(key + "kind/" + string(paneDiff)).Click()
	draw(u)
	if path.kind != paneDiff {
		t.Errorf("a click on Diff shows %s", path.kind)
	}
	n := len(ps.root.leaves())
	u.clicks.of(key + "right").Click()
	draw(u)
	if len(ps.root.leaves()) != n+1 {
		t.Errorf("split right made %d panes of %d", len(ps.root.leaves()), n)
	}
	u.clicks.of(key + "max").Click()
	draw(u)
	if ps.maxed != path {
		t.Error("maximise did not show the pane alone")
	}
	u.clicks.of(key + "close").Click()
	draw(u)
	if slices.Contains(ps.root.leaves(), path) || ps.maxed != nil {
		t.Error("close did not take the pane away")
	}
	p.selected = "another task"
	if u.panesOf(p) == ps {
		t.Error("another task has the same panes")
	}
}

// The diff pane shows what a unit's candidate changed: each file with what
// it added and removed, its lines coloured by what they are.
func TestTheDiffPaneShowsWhatAUnitChanged(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, rel)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("baseline/greet.go.before", "package greet\n\nfunc Greet() string { return \"hi\" }\n")
	write("candidates/CA-001-02/files/greet.go", "package greet\n\nfunc Greet() string { return \"hello\" }\n")
	c := &workspace.Change{Change: &artifact.Change{Dir: dir}, Items: []*workspace.Item{
		{Kind: "Candidate", ID: "CA-001-02", Fields: []workspace.Field{{Name: "Unit", Value: "WU-001-02"}}},
	}}
	u := &UI{docs: newDocs()}
	u.setTheme(false)
	got := u.diffOf(c, "WU-001-02")
	if len(got) != 2 {
		t.Fatalf("the diff is %d rows, want the file's head and its lines", len(got))
	}
	if none := u.diffOf(c, "WU-001-03"); len(none) != 1 {
		t.Errorf("a unit with no candidate shows %d rows", len(none))
	}
	for line, want := range map[string]colorNRGBA{"@@ -1,3 +1,3 @@": u.p.Accent, "+\treturn \"hello\"": u.p.OK, "-\treturn \"hi\"": u.p.Fail, " package greet": u.p.Text} {
		if _, fg := u.diffColors(line); fg != want {
			t.Errorf("%q is coloured %v", line, fg)
		}
	}
}

// A kind no pane shows is opened in a pane of its own, split off the last;
// one shown already is not opened twice (a question asked of a task whose
// conversation is not shown is answered where it can be read).
func TestAKindIsOpenedWhereNoPaneShowsIt(t *testing.T) {
	t.Parallel()
	ps := staged([]paneKind{panePath, paneSpec})
	n := len(ps.root.leaves())
	ps.open(paneChat)
	ps.open(paneChat)
	if !ps.shows(paneChat) || len(ps.root.leaves()) != n+1 {
		t.Errorf("opened, the panes are %d, showing the conversation %v", len(ps.root.leaves()), ps.shows(paneChat))
	}
	if ps.auto {
		t.Error("panes a pane was opened in still follow the stage")
	}
}

// A task's panes follow its stage — the specification while it is written
// or waits, the agent and what it changed while units are carried, what it
// changed once it has ended — and nothing else opens unasked; divided by
// the person, they stay as the person left them.
func TestPanesFollowTheTaskUntilThePersonDividesThem(t *testing.T) {
	t.Parallel()
	kinds := func(ps *panes) []paneKind {
		var out []paneKind
		for _, p := range ps.root.leaves() {
			out = append(out, p.kind)
		}
		return out
	}
	ps := staged([]paneKind{panePath})
	var s shown
	s.live, s.status[1] = true, flow.Working
	ps.follow(s)
	if got := kinds(ps); !slices.Equal(got, []paneKind{panePath, paneSpec}) {
		t.Errorf("while the specification is written: %v", got)
	}
	s.status[1], s.status[2], s.status[3], s.status[4] = flow.Done, flow.Done, flow.Done, flow.Working
	ps.follow(s)
	if got := kinds(ps); !slices.Equal(got, []paneKind{panePath, paneAgent, paneDiff}) {
		t.Errorf("while units are carried: %v", got)
	}
	s.status[4], s.status[5], s.status[6] = flow.Done, flow.Done, flow.Done
	ps.follow(s)
	if got := kinds(ps); !slices.Equal(got, []paneKind{panePath, paneDiff}) {
		t.Errorf("once ended: %v", got)
	}
	ps.split(ps.root.leaves()[0].id, layout.Vertical)
	mine := kinds(ps)
	s.status[4], s.v.Question = flow.Working, "Accept?"
	ps.follow(s)
	if got := kinds(ps); !slices.Equal(got, mine) {
		t.Errorf("panes the person divided moved with the stage: %v, not %v", got, mine)
	}
}

// The panes answer a terminal of panes' keys: ⌘D splits the focused pane
// right and focuses the new one, ⇧⌘D below; ⌘] and ⌘[ move along; ⌥⌘ and
// an arrow move to the nearest pane that way, as the panes were laid;
// ⇧⌘Enter maximises; ⌘W closes the pane, and the last pane's tab.
func TestThePanesAnswerTheKeysOfATerminal(t *testing.T) {
	u := testUI(t, nil, exampleDir(t))
	p := u.cur
	holding(p, executing(map[string][]harness.Event{"WU-001-02": {{Kind: harness.Said, Detail: "reading"}}}))
	draw(u)
	ps := u.panesOf(p)
	press := func(name key.Name, mods key.Modifiers) {
		t.Helper()
		if !u.shortcut(key.Event{Name: name, State: key.Press, Modifiers: mods}) {
			t.Fatalf("%v %v was not taken", mods, name)
		}
		draw(u)
	}
	first := ps.focused()
	if first.kind != panePath {
		t.Fatalf("the focus starts on %s", first.kind)
	}
	n := len(ps.root.leaves())
	press("D", key.ModShortcut)
	if len(ps.root.leaves()) != n+1 || ps.focused() == first {
		t.Fatalf("⌘D made %d panes, focus on %d", len(ps.root.leaves()), ps.focused().id)
	}
	split := ps.focused()
	press(key.NameLeftArrow, key.ModShortcut|key.ModAlt)
	if ps.focused() != first {
		t.Errorf("⌥⌘← from the new pane focused %s, not the one it was split from", ps.focused().kind)
	}
	press("]", key.ModShortcut)
	if ps.focused() != split {
		t.Errorf("⌘] from the first pane focused %s", ps.focused().kind)
	}
	press("[", key.ModShortcut)
	if ps.focused() != first {
		t.Errorf("⌘[ went to %s", ps.focused().kind)
	}
	press(key.NameReturn, key.ModShortcut|key.ModShift)
	if ps.maxed != first {
		t.Error("⇧⌘Enter did not maximise the focused pane")
	}
	press(key.NameReturn, key.ModShortcut|key.ModShift)
	press("W", key.ModShortcut)
	if slices.Contains(ps.root.leaves(), first) {
		t.Error("⌘W did not close the focused pane")
	}
	for len(ps.root.leaves()) > 1 {
		press("W", key.ModShortcut)
	}
	press("W", key.ModShortcut)
	if len(u.tabs) != 0 || inTask(p) {
		t.Errorf("⌘W on the last pane left %d tabs, %q on view", len(u.tabs), p.selected)
	}
}

// ⌃Tab shows the next tab, round the end; ⌃⇧Tab the one before.
func TestControlTabMovesAlongTheTabs(t *testing.T) {
	u := testUI(t, nil, exampleDir(t))
	p := u.cur
	waitFor(t, "the gate", func() bool { return p.checkedCount() == len(p.ws.Changes) })
	a, b := p.order[0].Change.Dir, p.order[1].Change.Dir
	held(p).show(a, p.order[0])
	draw(u)
	held(p).show(b, p.order[1])
	draw(u)
	tabKey := func(mods key.Modifiers) {
		if !u.shortcut(key.Event{Name: key.NameTab, State: key.Press, Modifiers: mods}) {
			t.Fatal("⌃Tab was not taken")
		}
		draw(u)
	}
	tabKey(key.ModCtrl)
	if p.selected != a {
		t.Errorf("⌃Tab from the last tab showed %q, not the first", p.selected)
	}
	tabKey(key.ModCtrl | key.ModShift)
	if p.selected != b {
		t.Errorf("⌃⇧Tab showed %q", p.selected)
	}
}
