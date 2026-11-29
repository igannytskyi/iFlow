package ui

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"gioui.org/layout"

	"github.com/igannytskyi/iflow/internal/artifact"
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
	if got := kinds(); !slices.Equal(got, []paneKind{panePath, paneAgent}) || ps.root.axis != layout.Horizontal {
		t.Fatalf("split into %v, %v", got, ps.root.axis)
	}
	second := ps.root.leaves()[1].id
	ps.split(second, layout.Vertical)
	if got := kinds(); !slices.Equal(got, []paneKind{panePath, paneAgent, paneDiff}) {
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
	if got := kinds(); !slices.Equal(got, []paneKind{panePath, paneDiff}) {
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
// conversation pane was closed is answered where it can be read).
func TestAKindIsOpenedWhereNoPaneShowsIt(t *testing.T) {
	t.Parallel()
	ps := defaultPanes()
	chat := slices.IndexFunc(ps.root.leaves(), func(p *pane) bool { return p.kind == paneChat })
	if chat < 0 {
		t.Fatal("a task's panes do not hold its conversation")
	}
	ps.close(ps.root.leaves()[chat].id)
	if ps.shows(paneChat) {
		t.Fatal("closed, the conversation is still shown")
	}
	n := len(ps.root.leaves())
	ps.open(paneChat)
	ps.open(paneChat)
	if !ps.shows(paneChat) || len(ps.root.leaves()) != n+1 {
		t.Errorf("opened, the panes are %d, showing the conversation %v", len(ps.root.leaves()), ps.shows(paneChat))
	}
}
