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

	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"github.com/igannytskyi/iflow/internal/estate"
	"github.com/igannytskyi/iflow/internal/flow"
	"github.com/igannytskyi/iflow/internal/method/gate"
	"github.com/igannytskyi/iflow/internal/method/meta"
	"github.com/igannytskyi/iflow/internal/screen/workspace"
	"github.com/igannytskyi/iflow/internal/service"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// This file is how a test puts the window in a state of a run: the run is
// held still at a view the test writes, and the window draws it as it
// draws the service's. No service, model or executor is started, nothing
// is waited for: a test of what the window shows of a run writes the
// service.State it needs and draws it. A test of the run itself — what the
// service does with an answer — is TestARunIsDrawnFromTaskToLanding's kind, not this.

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

// A shortcut pressed on the keyboard reaches the dispatcher through the
// window's router, modifiers and all — not only when called by hand.
func TestShortcutsArriveThroughTheRouter(t *testing.T) {
	greeting := filepath.Join(gate.Home(), "examples", "greeting")
	u := testUI(t, nil, greeting, t.TempDir())
	var r input.Router
	frame := func() {
		var ops op.Ops
		gtx := layout.Context{Ops: &ops, Source: r.Source()}
		u.keys(gtx)
		r.Frame(&ops)
	}
	frame()
	r.Queue(key.Event{Name: "N", Modifiers: key.ModShortcut, State: key.Press})
	frame()
	if u.cur.selected != newKey {
		t.Errorf("Cmd/Ctrl+N did not open a new intent: selected %q", u.cur.selected)
	}
	r.Queue(key.Event{Name: "2", Modifiers: key.ModShortcut, State: key.Press})
	frame()
	if u.cur != u.projects[1] {
		t.Error("Cmd/Ctrl+2 did not choose the second project")
	}
	u.preferring = true
	r.Queue(key.Event{Name: key.NameEscape, State: key.Press})
	frame()
	if u.preferring {
		t.Error("Escape did not close the settings")
	}
}

// The field a project's path is typed in closes on Escape, before anything
// else Escape would close, and keeps nothing typed.
func TestEscapeClosesThePathField(t *testing.T) {
	greeting := filepath.Join(gate.Home(), "examples", "greeting")
	k := &keyboard{t: t, u: testUI(t, nil, greeting)}
	k.u.addingTo, k.u.addMode, k.u.focusPath = k.u.sites[0], addFolder, true
	k.u.preferring = true
	k.frame()
	k.typed("/somewhere")
	if got := k.u.adding.Text(); got != "/somewhere" {
		t.Fatalf("the path field, opened, holds %q: it did not take the keyboard", got)
	}
	k.press(key.NameEscape, 0)
	if k.u.addingTo != nil {
		t.Fatal("Escape left the path field open")
	}
	if k.u.adding.Text() != "" {
		t.Errorf("the path field keeps %q after it closed", k.u.adding.Text())
	}
	if !k.u.preferring {
		t.Error("Escape closed the settings too, not the path field alone")
	}
}

// TestFramesAreInstant holds every view of a project to the workbench's
// first goal: once a view has been drawn, drawing it again takes well under
// a millisecond. The budget here is loose for slow machines; a frame that
// reads disk or recomputes what it showed last time blows through it.
func TestFramesAreInstant(t *testing.T) {
	u := testUI(t, nil, filepath.Join(gate.Home(), "examples", "greeting"))
	p := u.cur
	waitFor(t, "the gate", func() bool { return p.checkedCount() == len(p.ws.Changes) })
	frame := func() time.Duration {
		var ops op.Ops
		gtx := layout.Context{Ops: &ops, Metric: unit.Metric{PxPerDp: 2, PxPerSp: 2},
			Constraints: layout.Exact(image.Pt(2880, 1800)), Now: time.Now()}
		began := time.Now()
		u.frame(gtx)
		return time.Since(began)
	}
	c := p.order[0]
	views := []struct {
		name string
		set  func()
	}{
		{"overview", func() { p.selected = "" }},
		{"task", func() { held(p).show(c.Change.Dir, c) }},
		{"plan", func() { p.area = 2 }},
		{"execution", func() { p.area = 4 }},
		{"assurance", func() { p.area = 5 }},
		{"settings", func() { u.preferring = true }},
	}
	for _, v := range views {
		v.set()
		frame() // the first frame of a view reads and shapes what it shows
		// The best of many frames: what the code takes, not what a machine
		// busy with other work lets it have.
		best := time.Hour
		for range 30 {
			best = min(best, frame())
		}
		if best > 8*time.Millisecond {
			t.Errorf("%s: a frame takes %v", v.name, best)
		}
	}
}

// exampleDir is a real directory with content in it, so that a project
// built on it reads the way a real one does.
func exampleDir(t *testing.T) string {
	t.Helper()
	p := filepath.Join(gate.Home(), "examples", "greeting")
	if st, err := os.Stat(p); err != nil || !st.IsDir() {
		return t.TempDir()
	}
	return p
}

// buildUI makes a UI over n real directories: the example first, fresh
// temporary folders after. testUI makes the first project the current one.
func buildUI(t *testing.T, n int) *UI {
	t.Helper()
	if n < 2 {
		t.Fatal("shortcut tests need two or more projects")
	}
	paths := []string{exampleDir(t)}
	for i := 1; i < n; i++ {
		paths = append(paths, t.TempDir())
	}
	return testUI(t, nil, paths...)
}

// press builds the event the dispatcher is called with: a key pressed, with
// or without the platform shortcut modifier riding along.
func press(name key.Name, withShortcut bool) key.Event {
	e := key.Event{Name: name, State: key.Press}
	if withShortcut {
		e.Modifiers = key.ModShortcut
	}
	return e
}

// opened is everything the shortcuts are allowed to touch on a project.
// The whole struct compares with ==, pointer and all.
type opened struct {
	selected   string
	item       *workspace.Item
	handedView string
	foundation int
}

func openedOf(p *project) opened {
	return opened{p.selected, p.item, p.handedView, p.foundation}
}

// putOpen writes the fields the dispatcher reads directly: a task on view,
// an open object, a handover view and a foundation page. No existing
// method is used, so that the tests judge the dispatcher's own reading.
func putOpen(p *project, item *workspace.Item, handed string, foundation int) {
	p.selected = "changes/something-on-view"
	p.item = item
	p.handedView = handed
	p.foundation = foundation
}

// TestShortcutNOpensNewIntentInCurrentProject judges CR-049-01: the
// platform shortcut with N puts the current project on the new-intent view,
// reports the key handled, and touches nothing else.
func TestShortcutNOpensNewIntentInCurrentProject(t *testing.T) {
	u := buildUI(t, 2)
	cur, other := u.projects[0], u.projects[1]
	putOpen(cur, &workspace.Item{ID: "probe"}, "changes/x/steps", 7)
	putOpen(other, &workspace.Item{ID: "other"}, "changes/y", 3)
	beforeCur := openedOf(cur)
	beforeOther := openedOf(other)

	if !u.shortcut(key.Event{Name: key.Name("N"), Modifiers: key.ModShortcut, State: key.Press}) {
		t.Fatal("Cmd/Ctrl+N was not reported handled")
	}
	if cur.selected != newKey {
		t.Fatalf("after Cmd/Ctrl+N selected = %q, want newKey", cur.selected)
	}
	if now := openedOf(cur); now.item != beforeCur.item || now.handedView != beforeCur.handedView || now.foundation != beforeCur.foundation {
		t.Fatalf("Cmd/Ctrl+N moved open state: was %+v, now %+v", beforeCur, now)
	}
	if now := openedOf(other); now != beforeOther {
		t.Fatalf("Cmd/Ctrl+N moved another project: was %+v, now %+v", beforeOther, now)
	}
	if u.preferring {
		t.Error("Cmd/Ctrl+N opened the settings page")
	}

	// Pressing it again stays on the new-intent view, still handled.
	if !u.shortcut(press(key.Name("N"), true)) {
		t.Fatal("a second Cmd/Ctrl+N was not reported handled")
	}
	if cur.selected != newKey {
		t.Fatalf("after a second Cmd/Ctrl+N selected = %q, want newKey", cur.selected)
	}
}

// TestShortcutDigitsChooseNthProjectAndClearItsOpenState judges CR-049-02:
// the platform shortcut with 1..9 chooses the N-th project, clearing its
// open state the way the sidebar's project row does, while its handover
// view survives and every other project is untouched.
func TestShortcutDigitsChooseNthProjectAndClearItsOpenState(t *testing.T) {
	cases := []struct {
		digit key.Name
		count int
		pick  int
	}{
		{"1", 9, 0},
		{"2", 3, 1},
		{"9", 9, 8},
	}
	for _, tc := range cases {
		t.Run(string(tc.digit), func(t *testing.T) {
			u := buildUI(t, tc.count)
			pick := u.projects[tc.pick]
			putOpen(pick, &workspace.Item{ID: "probe"}, "changes/kept/here", 7)
			snapshots := make([]opened, len(u.projects))
			for i, p := range u.projects {
				snapshots[i] = openedOf(p)
			}

			if !u.shortcut(press(tc.digit, true)) {
				t.Fatalf("digit %s was not reported handled", tc.digit)
			}
			if u.cur != pick {
				t.Fatalf("digit %s chose a different project, want the %d-th", tc.digit, tc.pick+1)
			}
			if pick.selected != "" || pick.item != nil || pick.foundation != 0 {
				t.Fatalf("chosen project not cleared: selected %q, item %v, foundation %d", pick.selected, pick.item, pick.foundation)
			}
			if pick.handedView != "changes/kept/here" {
				t.Fatalf("chosen project's handedView = %q, want it left as it was", pick.handedView)
			}
			for i, p := range u.projects {
				if i == tc.pick {
					continue
				}
				if now := openedOf(p); now != snapshots[i] {
					t.Fatalf("project %d changed: was %+v, now %+v", i, snapshots[i], now)
				}
			}
		})
	}
}

// TestShortcutDigitOneOnCurrentProjectStillClearsOpenState judges
// CR-049-03: re-choosing the project that is already current runs the same
// sequence and clears its open state, leaving the handover view.
func TestShortcutDigitOneOnCurrentProjectStillClearsOpenState(t *testing.T) {
	u := buildUI(t, 2)
	p := u.projects[0] // testUI makes the first current already
	putOpen(p, &workspace.Item{ID: "probe"}, "changes/in/progress", 7)
	beforeOther := openedOf(u.projects[1])

	if !u.shortcut(press("1", true)) {
		t.Fatal("digit 1 on the current project was not reported handled")
	}
	if u.cur != p {
		t.Fatal("digit 1 moved off the already-current project")
	}
	if p.selected != "" || p.item != nil || p.foundation != 0 {
		t.Fatalf("re-choose did not clear open state: selected %q, item %v, foundation %d", p.selected, p.item, p.foundation)
	}
	if p.handedView != "changes/in/progress" {
		t.Fatalf("re-choose cleared handedView = %q, want it left as it was", p.handedView)
	}
	if now := openedOf(u.projects[1]); now != beforeOther {
		t.Fatalf("re-choose moved another project: was %+v, now %+v", beforeOther, now)
	}
}

// TestShortcutDigitBeyondProjectCountDoesNothing judges CR-049-04: a digit
// greater than the number of projects is unhandled and moves nothing.
func TestShortcutDigitBeyondProjectCountDoesNothing(t *testing.T) {
	for _, digit := range []key.Name{"5", "9"} {
		t.Run(string(digit), func(t *testing.T) {
			u := buildUI(t, 2)
			snapshots := make([]opened, len(u.projects))
			for i, p := range u.projects {
				snapshots[i] = openedOf(p)
			}

			if u.shortcut(press(digit, true)) {
				t.Fatalf("digit %s with two projects was reported handled", digit)
			}
			if u.cur != u.projects[0] {
				t.Fatalf("digit %s changed which project is current", digit)
			}
			for i, p := range u.projects {
				if now := openedOf(p); now != snapshots[i] {
					t.Fatalf("digit %s changed project %d: was %+v, now %+v", digit, i, snapshots[i], now)
				}
			}
		})
	}
}

// TestShortcutIgnoresReleaseEvents judges CR-049-05: a release of any name
// the shortcuts claim is never consumed and changes nothing.
func TestShortcutIgnoresReleaseEvents(t *testing.T) {
	u := buildUI(t, 2)
	p := u.projects[0]
	putOpen(p, &workspace.Item{ID: "probe"}, "changes/x", 7)
	u.preferring = true
	before := openedOf(p)
	beforeOther := openedOf(u.projects[1])

	releases := []key.Event{
		{Name: "N", Modifiers: key.ModShortcut, State: key.Release},
		{Name: "2", Modifiers: key.ModShortcut, State: key.Release},
		{Name: key.NameEscape, State: key.Release},
	}
	for _, e := range releases {
		if u.shortcut(e) {
			t.Fatalf("release of %q was reported handled", e.Name)
		}
	}
	if now := openedOf(p); now != before {
		t.Fatalf("a release changed the chosen project: was %+v, now %+v", before, now)
	}
	if now := openedOf(u.projects[1]); now != beforeOther {
		t.Fatalf("a release changed another project: was %+v, now %+v", beforeOther, now)
	}
	if !u.preferring {
		t.Error("a release closed the settings page")
	}
}

// TestEscapeClosesOpenObjectFirst judges CR-049-06: with an object open,
// Escape closes only the object, whatever modifiers ride along.
func TestEscapeClosesOpenObjectFirst(t *testing.T) {
	for _, withShortcut := range []bool{false, true} {
		t.Run("shortcut"+map[bool]string{false: "No", true: "Yes"}[withShortcut], func(t *testing.T) {
			u := buildUI(t, 2)
			p := u.projects[0]
			putOpen(p, &workspace.Item{ID: "probe"}, "changes/x/steps", 7)
			u.preferring = true
			beforeOther := openedOf(u.projects[1])

			if !u.shortcut(press(key.NameEscape, withShortcut)) {
				t.Fatalf("Escape (shortcut modifier = %v) was not reported handled", withShortcut)
			}
			if p.item != nil {
				t.Fatalf("Escape left the object open: %v", p.item)
			}
			if p.handedView != "changes/x/steps" {
				t.Fatalf("Escape changed handedView to %q, want it untouched", p.handedView)
			}
			if p.foundation != 7 {
				t.Fatalf("Escape changed foundation to %d, want it untouched", p.foundation)
			}
			if !u.preferring {
				t.Error("Escape closed the settings page along with the object")
			}
			if now := openedOf(u.projects[1]); now != beforeOther {
				t.Fatalf("Escape moved another project: was %+v, now %+v", beforeOther, now)
			}
		})
	}
}

// TestEscapeClosesHandoverOnlyWhenNoObjectOpen judges CR-049-07: with no
// object open, Escape empties the handover view and nothing else.
func TestEscapeClosesHandoverOnlyWhenNoObjectOpen(t *testing.T) {
	u := buildUI(t, 2)
	p := u.projects[0]
	putOpen(p, nil, "changes/agent/handover", 7)
	u.preferring = true
	beforeOther := openedOf(u.projects[1])

	if !u.shortcut(press(key.NameEscape, false)) {
		t.Fatal("Escape over a handover was not reported handled")
	}
	if p.handedView != "" {
		t.Fatalf("Escape left handedView = %q, want it emptied", p.handedView)
	}
	if p.item != nil {
		t.Fatalf("Escape opened an object: %v", p.item)
	}
	if p.foundation != 7 {
		t.Fatalf("Escape changed foundation to %d, want it untouched", p.foundation)
	}
	if !u.preferring {
		t.Error("Escape closed the settings page along with the handover")
	}
	if now := openedOf(u.projects[1]); now != beforeOther {
		t.Fatalf("Escape moved another project: was %+v, now %+v", beforeOther, now)
	}
}

// TestEscapeClosesFoundationOnlyWhenNoObjectOrHandover judges CR-049-08:
// with no object or handover open, Escape resets the foundation page and
// leaves the settings page open.
func TestEscapeClosesFoundationOnlyWhenNoObjectOrHandover(t *testing.T) {
	u := buildUI(t, 2)
	p := u.projects[0]
	putOpen(p, nil, "", 7)
	u.preferring = true
	beforeOther := openedOf(u.projects[1])

	if !u.shortcut(press(key.NameEscape, false)) {
		t.Fatal("Escape over the foundation page was not reported handled")
	}
	if p.foundation != 0 {
		t.Fatalf("Escape left foundation = %d, want it reset to zero", p.foundation)
	}
	if p.item != nil || p.handedView != "" {
		t.Fatalf("Escape opened object or handover: item %v, handedView %q", p.item, p.handedView)
	}
	if !u.preferring {
		t.Error("Escape closed the settings page along with the foundation page")
	}
	if now := openedOf(u.projects[1]); now != beforeOther {
		t.Fatalf("Escape moved another project: was %+v, now %+v", beforeOther, now)
	}
}

// TestEscapeClosesSettingsLast judges CR-049-09: with nothing else open,
// Escape closes the settings page, exactly one layer per press.
func TestEscapeClosesSettingsLast(t *testing.T) {
	u := buildUI(t, 2)
	p := u.projects[0]
	before := openedOf(p)
	beforeOther := openedOf(u.projects[1])
	u.preferring = true

	if !u.shortcut(press(key.NameEscape, false)) {
		t.Fatal("Escape over the settings page was not reported handled")
	}
	if u.preferring {
		t.Error("Escape left the settings page open")
	}
	if now := openedOf(p); now != before {
		t.Fatalf("Escape closing the settings moved the project: was %+v, now %+v", before, now)
	}
	if now := openedOf(u.projects[1]); now != beforeOther {
		t.Fatalf("Escape moved another project: was %+v, now %+v", beforeOther, now)
	}
}

// TestEscapeWithNothingOpenAndUnclaimedKeysAreUnhandled judges CR-049-10:
// Escape with nothing open and a key the shortcuts do not claim are both
// left to the handler that follows.
func TestEscapeWithNothingOpenAndUnclaimedKeysAreUnhandled(t *testing.T) {
	u := buildUI(t, 2)
	p := u.projects[0]
	before := openedOf(p)
	beforeOther := openedOf(u.projects[1])
	u.preferring = false

	if u.shortcut(press(key.NameEscape, false)) {
		t.Fatal("Escape with nothing open was reported handled")
	}
	if u.shortcut(press("a", false)) {
		t.Fatal("an unclaimed key was reported handled")
	}
	if now := openedOf(p); now != before {
		t.Fatalf("an unhandled key changed the chosen project: was %+v, now %+v", before, now)
	}
	if now := openedOf(u.projects[1]); now != beforeOther {
		t.Fatalf("an unhandled key changed another project: was %+v, now %+v", beforeOther, now)
	}
	if u.preferring {
		t.Error("an unhandled key opened the settings page")
	}
}

// TestShortcutWithNoProjectsIsUnhandled judges the empty-estate edge: with
// no project list and nothing chosen, every key is unhandled.
func TestShortcutWithNoProjectsIsUnhandled(t *testing.T) {
	u := buildUI(t, 2)
	u.projects, u.cur = nil, nil

	for _, e := range []key.Event{
		press("N", true),
		press("1", true),
		press(key.NameEscape, false),
	} {
		if u.shortcut(e) {
			t.Fatalf("key %q was handled with no projects", e.Name)
		}
	}
}

// A task is listed by what the person wrote, not by the author's statement
// of it in the domain's words.
func TestATaskIsListedInThePersonsOwnWords(t *testing.T) {
	c := &workspace.Change{Items: []*workspace.Item{
		{Kind: "Intent", ID: "INT-1", Fields: []workspace.Field{{Name: "Statement", Value: "A change that lists one artifact"}}},
		{Kind: "Crossing", ID: "record #1", Fields: []workspace.Field{{Name: "Stage", Value: "intent"}, {Name: "Note", Value: "i want the full diff at the end"}}},
	}}
	if got := taskTitle(c); got != "i want the full diff at the end" {
		t.Errorf("listed as %q", got)
	}
	c.Items = c.Items[:1]
	if got := taskTitle(c); got != "A change that lists one artifact" {
		t.Errorf("without the record, listed as %q", got)
	}
}
