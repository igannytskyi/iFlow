package ui

import (
	"image"
	"slices"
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

// What a phase produced and what its agents did are windows apart: a click
// on an artifact, given as the person's, opens it in a window of its own;
// another artifact is shown in that same window; and the windows answer
// their controls — split, maximise and restore, close.
func TestArtifactsOpenInAWindowOfTheirOwn(t *testing.T) {
	u := testUI(t, nil, exampleDir(t))
	p := u.cur
	waitFor(t, "the gate", func() bool { return p.checkedCount() == len(p.ws.Changes) })
	c := p.order[0]
	held(p).show(c.Change.Dir, c)
	p.area = 1
	draw(u)
	ws := u.windowsOf(p)
	kinds := func() []winKind {
		var out []winKind
		for _, w := range ws.root.leaves() {
			out = append(out, w.kind)
		}
		return out
	}
	if got := kinds(); !slices.Equal(got, []winKind{winProgress, winPhase, winWork, winCosts}) {
		t.Fatalf("a task opens in windows %v", got)
	}
	items := c.InArea(1)
	if len(items) < 2 {
		t.Fatal("the example's first phase produced less than two artifacts")
	}
	open := func(it *workspace.Item) {
		u.clicks.of("item/" + p.path + "/" + it.Kind + "/" + it.ID).Click()
		draw(u)
	}
	open(items[0])
	open(items[1])
	var art *window
	for _, w := range ws.root.leaves() {
		if w.kind == winArtifact {
			if art != nil {
				t.Fatal("a second artifact opened a second window")
			}
			art = w
		}
	}
	if art == nil || art.item != items[1] {
		t.Fatalf("the artifact clicked is not in a window of its own: %v", kinds())
	}
	press := func(w *window, control string) {
		u.clicks.of(winKey(p, w) + control).Click()
		draw(u)
	}
	press(art, "max")
	if ws.maxed != art {
		t.Error("maximise did not show the window alone")
	}
	press(art, "max")
	press(art, "right")
	if len(ws.root.leaves()) != 6 {
		t.Errorf("split right made %d windows", len(ws.root.leaves()))
	}
	press(art, "close")
	if slices.Contains(ws.root.leaves(), art) || len(ws.root.leaves()) != 5 {
		t.Errorf("close left %v", kinds())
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

// A window carried by its title is laid on the side of the window it is
// let go over, the neighbour it leaves taking its room; the side is the one
// the pointer is nearest. The conversation opens in a window of its own,
// once.
func TestAWindowIsLaidWhereItIsCarried(t *testing.T) {
	t.Parallel()
	ws := defaultWindows()
	byKind := func(k winKind) *window {
		for _, w := range ws.root.leaves() {
			if w.kind == k {
				return w
			}
		}
		t.Fatalf("no window shows %s", k)
		return nil
	}
	kinds := func() []winKind {
		var out []winKind
		for _, w := range ws.root.leaves() {
			out = append(out, w.kind)
		}
		return out
	}
	ws.move(byKind(winCosts).id, byKind(winPhase).id, sideLeft)
	if got := kinds(); !slices.Equal(got, []winKind{winProgress, winCosts, winPhase, winWork}) {
		t.Errorf("the costs laid left of the phase: %v", got)
	}
	ws.move(byKind(winWork).id, byKind(winProgress).id, sideTop)
	if got := kinds(); !slices.Equal(got, []winKind{winWork, winProgress, winCosts, winPhase}) {
		t.Errorf("the work laid over the progress: %v", got)
	}
	r := image.Rect(0, 0, 100, 100)
	for pt, want := range map[image.Point]side{{5, 50}: sideLeft, {95, 50}: sideRight, {50, 4}: sideTop, {50, 97}: sideBottom} {
		if got := sideOf(r, pt); got != want {
			t.Errorf("%v is nearest side %v, want %v", pt, got, want)
		}
	}
	n := len(ws.root.leaves())
	ws.openChat()
	ws.openChat()
	if len(ws.root.leaves()) != n+1 || byKind(winChat) == nil {
		t.Errorf("the conversation opened %d windows", len(ws.root.leaves())-n)
	}
}
