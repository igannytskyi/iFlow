package ui

import (
	"context"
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
	"github.com/igannytskyi/iflow/internal/gate"
	"github.com/igannytskyi/iflow/internal/harness"
	"github.com/igannytskyi/iflow/internal/protocol"
)

// This file is how a test puts the window in a state of a run: the run is
// held still at a view the test writes, and the window draws it as it
// draws the service's. No service, model or executor is started, nothing
// is waited for: a test of what the window shows of a run writes the
// flow.View it needs and draws it. A test of the run itself — what the
// service does with an answer — is TestRunRenders's kind, not this.

// heldRun is a run held at one view; what the person answers it is kept,
// for the test to read.
type heldRun struct {
	mu       sync.Mutex
	v        flow.View
	accepted int
	refused  []string
	stopped  int
}

func (h *heldRun) View() flow.View {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.v
}

// set moves the run to v, as the service moving it would.
func (h *heldRun) set(v flow.View) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.v = v
}

func (h *heldRun) Accept() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.accepted++
}

func (h *heldRun) Refuse(why string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.refused = append(h.refused, why)
}

func (h *heldRun) Stop() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.stopped++
}

// holding puts p on a run held at v, on view as a run the window started,
// in the area the run is in.
func holding(p *project, v flow.View) *heldRun {
	h := &heldRun{v: v}
	p.run, p.live, p.seen, p.item, p.selected = h, nil, 0, nil, runKey
	p.area = current(v, len(v.Steps))
	return h
}

// executing is a run in execution, its earlier areas done, whose agents
// wrote the events given, by unit.
func executing(agent map[string][]harness.Event) flow.View {
	v := flow.View{Statement: "make it possible to shout", Agent: agent}
	for i := 1; i <= 3; i++ {
		v.Areas[i] = flow.Done
	}
	v.Areas[4] = flow.Working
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

// A run held in execution draws a feed of each unit its agents wrote for,
// and a click on a feed's control, given as the person's, opens that
// unit's feed and no other: the window's state is the test's to write, and
// what the window does with it is what is judged.
func TestAHeldRunIsDrawnAsTheServicesIs(t *testing.T) {
	u := testUI(t, nil, exampleDir(t))
	p := u.cur
	h := holding(p, executing(map[string][]harness.Event{
		"WU-001-02": {{Kind: harness.Called, Tool: "read_file", Detail: "greet.go"}, {Kind: harness.Got, Detail: "package greet"}},
		"WU-001-03": {{Kind: harness.Said, Detail: "the tests build"}},
	}))
	if p.area != 4 {
		t.Fatalf("a run in execution opens on area %d", p.area)
	}
	draw(u)
	feeds := controls(u, "feed/"+p.path+"/")
	if len(feeds) != 2 {
		t.Fatalf("the feeds laid out are %v, want one for each of the two units", feeds)
	}

	u.clicks.of("feed/" + p.path + "/WU-001-02").Click()
	draw(u)
	if !p.open["WU-001-02"] || p.open["WU-001-03"] {
		t.Errorf("a click on one unit's feed opened %v", p.open)
	}

	// The run moves as the service would move it, and the window follows.
	v := h.View()
	v.Areas[4], v.Areas[5] = flow.Done, flow.Working
	h.set(v)
	draw(u)
	if h.accepted != 0 || h.stopped != 0 || len(h.refused) != 0 {
		t.Errorf("drawing answered the run: %+v", h)
	}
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
	id, err := u.client.Start(context.Background(), protocol.StartParams{Project: elsewhere, Statement: "make it possible to shout"})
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
	held := u.runOf[id] == p
	u.runsMu.Unlock()
	if !held {
		t.Error("the run is not held as the project's: what it moves would not be told")
	}
	waitFor(t, "the run's view", func() bool { v, ok := p.view(); return ok && v.Statement != "" })
}
