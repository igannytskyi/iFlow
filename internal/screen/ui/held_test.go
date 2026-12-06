package ui

import (
	"context"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"github.com/igannytskyi/iflow/internal/estate"
	"github.com/igannytskyi/iflow/internal/flow"
	"github.com/igannytskyi/iflow/internal/method/gate"
	"github.com/igannytskyi/iflow/internal/method/meta"
	"github.com/igannytskyi/iflow/internal/service"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// This file is how a test puts the window in a state of a run: the run is
// held still at a view the test writes, and the window draws it as it
// draws the service's. No service, model or executor is started, nothing
// is waited for: a test of what the window shows of a run writes the
// service.State it needs and draws it. A test of the run itself — what the
// service does with an answer — is TestRunRenders's kind, not this.

// heldRun is a run held at one view; what the person answers it is kept,
// for the test to read.
type heldRun struct {
	mu       sync.Mutex
	v        service.State
	accepted int
	refused  []string
	stopped  int
}

func (h *heldRun) View() service.State {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.v
}

// set moves the run to v, as the service moving it would.
func (h *heldRun) set(v service.State) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.v = v
}

func (h *heldRun) Accept() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.accepted++
}

func (h *heldRun) Refuse(why string, notes []meta.LineNote) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.refused = append(h.refused, meta.WithNotes(why, notes))
}

func (h *heldRun) Stop() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.stopped++
}

// holding puts p on a run held at v, on view as a run the window started,
// in the area the run is in.
func holding(p *project, v service.State) *heldRun {
	h := &heldRun{v: v}
	p.run, p.live, p.seen, p.item, p.selected = h, nil, 0, nil, runKey
	p.area = current(v, len(v.Steps))
	return h
}

// executing is a run in execution, its earlier areas done, whose agents
// wrote the events given, by unit.
func executing(agent map[string][]protocol.Event) service.State {
	v := service.State{Statement: "make it possible to shout", Agent: agent}
	for i := 1; i <= 3; i++ {
		v.Areas[i] = protocol.Done
	}
	v.Areas[4] = protocol.Working
	return v
}

// draw lays the window out twice, as painter.paint does — the first frame
// takes in clicks, the second is what a person sees — with no GPU: for a
// test that asks what the window laid out, not how it looks.
func draw(u *UI) {
	gtx := func(ops *op.Ops) C {
		return layout.Context{Ops: ops, Metric: unit.Metric{PxPerDp: shotScale, PxPerSp: shotScale},
			Constraints: layout.Exact(image.Pt(shotW*shotScale, shotH*shotScale)), Now: time.Now()}
	}
	var ops op.Ops
	u.frame(gtx(&ops))
	ops.Reset()
	u.frame(gtx(&ops))
}

// controls is the names of the controls laid out whose names begin with
// prefix.
func controls(u *UI, prefix string) []string {
	var out []string
	for name := range u.clicks {
		if strings.HasPrefix(name, prefix) {
			out = append(out, name)
		}
	}
	return out
}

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

// mustShown is the task p has on view.
func mustShown(t *testing.T, p *project) shown {
	t.Helper()
	s, ok := p.shownOf()
	if !ok {
		t.Fatal("no task is on view")
	}
	return s
}

// A run the service carries that the window did not start — the bench's,
// a terminal's — is shown: in a project of its own, named as the service
// names it and not kept among the person's, on view at the run.
func TestARunStartedElsewhereIsShown(t *testing.T) {
	est := estate.NewLocal()
	cfg := flow.Config{Model: cannedModel{}, Executor: cannedExecutor{}, Estate: est, Gate: gate.New(est), Person: "a test"}
	u := testUI(t, &cfg, exampleDir(t))
	elsewhere := filepath.Join(t.TempDir(), "greet")
	if err := os.MkdirAll(elsewhere, 0o755); err != nil {
		t.Fatal(err)
	}
	id, err := u.here().client().Start(context.Background(), protocol.StartParams{Project: elsewhere, Statement: "make it possible to shout"})
	if err != nil {
		t.Fatal(err)
	}
	var p *project
	waitFor(t, "the run started elsewhere", func() bool {
		draw(u)
		i := slices.IndexFunc(u.projects, func(p *project) bool { return p.path == elsewhere })
		if i < 0 {
			return false
		}
		p = u.projects[i]
		return p.run != nil
	})
	if !p.visiting || slices.Contains(u.settings.Projects, elsewhere) {
		t.Errorf("the run's project is kept among the person's: visiting %v, %v", p.visiting, u.settings.Projects)
	}
	if p.selected != runKey {
		t.Errorf("the run's project is not on view at the run: %q", p.selected)
	}
	u.runsMu.Lock()
	held := u.runOf[runRef{u.here(), id}] == p
	u.runsMu.Unlock()
	if !held {
		t.Error("the run is not held as the project's: what it moves would not be told")
	}
	waitFor(t, "the run's view", func() bool { v, ok := p.view(); return ok && v.Statement != "" })
}

// When the service the window speaks to ends — a new build replaced it —
// the window connects to the one after it, and shows the runs that one
// carries.
func TestTheWindowFollowsTheServiceThatReplacedIt(t *testing.T) {
	est := estate.NewLocal()
	cfg := flow.Config{Model: cannedModel{}, Executor: cannedExecutor{}, Estate: est, Gate: gate.New(est), Person: "a test"}
	// Made before the service after it, so that it is removed after that
	// service has ended (cleanups run last first).
	elsewhere := filepath.Join(t.TempDir(), "greet")
	if err := os.MkdirAll(elsewhere, 0o755); err != nil {
		t.Fatal(err)
	}
	u, socket := testUIServed(t, &cfg, exampleDir(t))
	ctx := context.Background()
	old := u.here().client()
	if _, err := old.Shutdown(ctx, true); err != nil {
		t.Fatal(err)
	}
	if err := service.Gone(ctx, socket, 10*time.Second); err != nil {
		t.Fatal(err)
	}
	sctx, stop := context.WithCancel(ctx)
	t.Cleanup(stop)
	l, err := service.Listen(sctx, socket)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		_ = service.New(sctx, service.Config{Maker: service.FlowMaker{Config: func() (flow.Config, string) { return cfg, "" }}, Gate: cfg.Gate, Estate: cfg.Estate, Person: "a test"}).Serve(sctx, l)
	}()
	waitFor(t, "the window to speak to the new service", func() bool { draw(u); return u.here().client() != old })

	next, err := service.Dial(ctx, socket, "another screen", nil)
	if err != nil {
		t.Fatal(err)
	}
	// Ended before the run's folder is removed, its run with it: a run
	// stopped writes that it stopped.
	t.Cleanup(func() {
		_, _ = next.Shutdown(ctx, false)
		_ = service.Gone(ctx, socket, 30*time.Second)
		next.Close()
	})
	if _, err := next.Start(ctx, protocol.StartParams{Project: elsewhere, Statement: "make it possible to shout"}); err != nil {
		t.Fatal(err)
	}
	// Shown, and waiting for the person: it writes nothing more.
	waitFor(t, "the new service's run", func() bool {
		draw(u)
		return slices.ContainsFunc(u.projects, func(p *project) bool {
			return p.path == elsewhere && p.run != nil && p.run.View().Question != ""
		})
	})
}
