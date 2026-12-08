package ui

import (
	"fmt"
	"slices"
	"testing"

	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// A run held in execution shows its execution on the right: the unit at
// work, its agent's steps beside what it changed, and every unit the run
// wrote for to choose; a click on another unit, given as the person's,
// shows that one. The window's state is the test's to write, and what the
// window does with it is what is judged.
func TestAHeldRunIsDrawnAsTheServicesIs(t *testing.T) {
	u := testUI(t, nil, exampleDir(t))
	p := u.cur
	h := holding(p, executing(map[string][]protocol.Event{
		"WU-001-02": {{Kind: protocol.KindCalled, Tool: "read_file", Detail: "greet.go"}, {Kind: protocol.KindGot, Detail: "package greet"}},
		"WU-001-03": {{Kind: protocol.KindSaid, Detail: "the tests build"}, {Kind: protocol.KindEnded}},
	}))
	if p.area != 4 {
		t.Fatalf("a run in execution opens on area %d", p.area)
	}
	draw(u)
	feeds := controls(u, "feed/"+p.path+"/")
	if !slices.Contains(feeds, "feed/"+p.path+"/WU-001-02") {
		t.Fatalf("the agent at work is not shown: %v", feeds)
	}
	if units := controls(u, "exec/"+p.path+"/unit/"); len(units) != 2 {
		t.Fatalf("the units offered are %v, want both", units)
	}

	u.clicks.of("exec/" + p.path + "/unit/WU-001-03").Click()
	draw(u)
	if p.unit != "WU-001-03" || !slices.Contains(controls(u, "feed/"+p.path+"/"), "feed/"+p.path+"/WU-001-03") {
		t.Errorf("a click on another unit did not show it: %q", p.unit)
	}

	// The run moves as the service would move it, and the window follows.
	v := h.View()
	v.Areas[4], v.Areas[5] = protocol.Done, protocol.Working
	h.set(v)
	draw(u)
	if h.accepted != 0 || h.stopped != 0 || len(h.refused) != 0 {
		t.Errorf("drawing answered the run: %+v", h)
	}
}

// The window on the right is the phase the task waits on the person in,
// whatever was chosen; else the phase chosen on the left, by a click given
// as the person's.
func TestThePhaseShownIsTheOneThatAsksOrTheOneChosen(t *testing.T) {
	u := testUI(t, nil, exampleDir(t))
	p := u.cur
	v := executing(nil)
	h := holding(p, v)
	draw(u)
	if n := u.phaseOf(p, mustShown(t, p)); n != 4 {
		t.Fatalf("a run in execution shows phase %d", n)
	}
	u.clicks.of(fmt.Sprintf("graph/%s/%d", p.path, 2)).Click()
	draw(u)
	if n := u.phaseOf(p, mustShown(t, p)); n != 2 {
		t.Errorf("the phase chosen shows %d", n)
	}
	v.Areas[5], v.Question = protocol.Waiting, "Does it hold?"
	h.set(v)
	draw(u)
	if n := u.phaseOf(p, mustShown(t, p)); n != 5 {
		t.Errorf("the phase that asks the person is not shown: %d", n)
	}
}
