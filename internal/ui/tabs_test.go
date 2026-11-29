package ui

import (
	"reflect"
	"testing"

	"gioui.org/layout"
)

// Each task opened is a tab; a click on a tab, given as the person's,
// brings its task back with its own panes; closing the tab on view shows
// the one before it, and closing the last shows the project.
func TestTasksOpenedAreTabs(t *testing.T) {
	u := testUI(t, nil, exampleDir(t))
	p := u.cur
	waitFor(t, "the gate", func() bool { return p.checkedCount() == len(p.ws.Changes) })
	first, second := p.order[0], p.order[1]

	held(p).show(first.Change.Dir, first)
	draw(u)
	firstPanes := u.panesOf(p)
	held(p).show(second.Change.Dir, second)
	draw(u)
	if len(u.tabs) != 2 {
		t.Fatalf("two tasks opened are %d tabs", len(u.tabs))
	}

	u.clicks.of("tab/" + p.path + "/" + first.Change.Dir).Click()
	draw(u)
	if p.selected != first.Change.Dir || u.panesOf(p) != firstPanes {
		t.Errorf("the tab did not bring its task back with its panes: %q", p.selected)
	}

	u.clicks.of("tab/close/" + p.path + "/" + first.Change.Dir).Click()
	draw(u)
	if len(u.tabs) != 1 || p.selected != second.Change.Dir {
		t.Errorf("closing the tab on view left %d tabs, showing %q", len(u.tabs), p.selected)
	}
	u.clicks.of("tab/close/" + p.path + "/" + second.Change.Dir).Click()
	draw(u)
	if len(u.tabs) != 0 || p.selected != "" {
		t.Errorf("closing the last tab left %d tabs, showing %q", len(u.tabs), p.selected)
	}
}

// A task that waits for the person is counted for the Dock's badge; one at
// work, or finished, is not.
func TestTheTasksWaitingForThePersonAreCounted(t *testing.T) {
	u := testUI(t, nil, exampleDir(t))
	p := u.cur
	v := executing(nil)
	h := holding(p, v)
	if u.waiting() != 0 {
		t.Errorf("a task at work is counted as waiting")
	}
	v.Question = "Accept the criteria?"
	h.set(v)
	if u.waiting() != 1 {
		t.Errorf("a task waiting for the person is not counted")
	}
	v.Finished = true
	h.set(v)
	if u.waiting() != 0 {
		t.Errorf("a finished task is counted as waiting")
	}
}

// The tabs and each task's panes are kept, and a window opened after finds
// them as they were left: the same tasks, divided the same way.
func TestTabsAndPanesAreKeptBetweenSessions(t *testing.T) {
	u := testUI(t, nil, exampleDir(t))
	p := u.cur
	waitFor(t, "the gate", func() bool { return p.checkedCount() == len(p.ws.Changes) })
	dir := p.order[0].Change.Dir
	held(p).show(dir, p.order[0])
	draw(u)
	ps := u.panesOf(p)
	ps.split(ps.root.leaves()[0].id, layout.Vertical)
	ps.root.leaves()[0].kind = paneChat
	u.acted = true
	draw(u)
	want := ps.root.saved()

	later := testUI(t, nil, exampleDir(t))
	later.settings.Tabs, later.settings.Panes = u.settings.Tabs, u.settings.Panes
	later.restoreTabs()
	q := later.cur
	if len(later.tabs) != 1 || later.tabs[0] != (tab{q.path, dir}) {
		t.Fatalf("the window opened after has the tabs %v", later.tabs)
	}
	held(q).show(dir, q.order[0])
	got := later.panesOf(q).root.saved()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the panes came back as\n%+v\nnot\n%+v", got, want)
	}
	if restored(&savedTile{Kind: "Gone"}) != nil {
		t.Error("a pane of a kind there is no more was restored")
	}
}
