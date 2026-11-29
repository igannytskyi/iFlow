package ui

import (
	"testing"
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
