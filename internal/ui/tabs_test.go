package ui

import (
	"testing"

	"github.com/igannytskyi/iflow/internal/flow"
	"github.com/igannytskyi/iflow/internal/workspace"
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
	held(p).show(second.Change.Dir, second)
	draw(u)
	if len(u.tabs) != 2 {
		t.Fatalf("two tasks opened are %d tabs", len(u.tabs))
	}

	u.clicks.of("tab/" + p.path + "/" + first.Change.Dir).Click()
	draw(u)
	if p.selected != first.Change.Dir {
		t.Errorf("the tab did not bring its task back: %q", p.selected)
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

// The tabs are kept, and a window opened after finds the same tasks open.
func TestTabsAreKeptBetweenSessions(t *testing.T) {
	u := testUI(t, nil, exampleDir(t))
	p := u.cur
	waitFor(t, "the gate", func() bool { return p.checkedCount() == len(p.ws.Changes) })
	dir := p.order[0].Change.Dir
	held(p).show(dir, p.order[0])
	draw(u)
	u.acted = true
	draw(u)

	later := testUI(t, nil, exampleDir(t))
	later.settings.Tabs = u.settings.Tabs
	later.restoreTabs()
	if len(later.tabs) != 1 || later.tabs[0] != (tab{later.cur.path, dir}) {
		t.Fatalf("the window opened after has the tabs %v", later.tabs)
	}
}

// A phase's window keeps what it produced apart from what its agents did:
// a click on an artifact, given as the person's, opens it to read in a tab
// of its own beside the work; the work's tab shows the work again, and an
// artifact's tab closed shows the one before it.
func TestAnArtifactOpensInATabOfItsOwn(t *testing.T) {
	u := testUI(t, nil, exampleDir(t))
	p := u.cur
	waitFor(t, "the gate", func() bool { return p.checkedCount() == len(p.ws.Changes) })
	c := p.order[0]
	held(p).show(c.Change.Dir, c)
	p.area = 1
	draw(u)
	var first, second *workspace.Item
	for _, it := range c.InArea(1) {
		if first == nil {
			first = it
		} else if second == nil {
			second = it
		}
	}
	if first == nil || second == nil {
		t.Fatal("the example's first phase produced less than two artifacts")
	}
	open := func(it *workspace.Item) {
		u.clicks.of("item/" + p.path + "/" + it.Kind + "/" + it.ID).Click()
		draw(u)
	}
	open(first)
	open(second)
	if p.item != second || len(p.views) != 2 {
		t.Fatalf("two artifacts opened are %d tabs, %v on view", len(p.views), p.item)
	}
	u.clicks.of("phase/tab/" + p.path + "/work").Click()
	draw(u)
	if p.item != nil {
		t.Error("the work's tab did not show the work")
	}
	u.clicks.of("phase/tab/" + p.path + "/" + second.Kind + "/" + second.ID).Click()
	draw(u)
	u.clicks.of("phase/tab/close/" + p.path + "/" + second.Kind + "/" + second.ID).Click()
	draw(u)
	if len(p.views) != 1 || p.item != first {
		t.Errorf("closing the tab on view left %d tabs, %v on view", len(p.views), p.item)
	}
}

// While a task waits for the person, the box at the foot answers it: what
// they write is what they want changed, and sending it sends the task
// back with their words; turned to Ask, the box asks again.
func TestTheBoxAnswersWhatTheTaskWaitsFor(t *testing.T) {
	u := testUI(t, nil, exampleDir(t))
	p := u.cur
	v := executing(nil)
	v.Areas[1], v.Areas[4], v.Question = flow.Waiting, flow.Idle, "Accept the specification?"
	h := holding(p, v)
	draw(u)
	if !u.answering(p) {
		t.Fatal("the box does not answer the question the task waits on")
	}
	if len(u.waitingRows()) != 1 {
		t.Error("the task waiting is not among what waits for the person")
	}
	p.ground.SetText("say what an empty name shouts")
	u.clicks.of("run/send/" + p.path).Click()
	draw(u)
	if len(h.refused) != 1 || h.refused[0] != "say what an empty name shouts" {
		t.Errorf("the task was sent back with %q", h.refused)
	}
	u.clicks.of("chat/mode/ask/" + p.path).Click()
	draw(u)
	if u.answering(p) {
		t.Error("turned to Ask, the box still answers")
	}
}
