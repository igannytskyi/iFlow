package ui

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"gioui.org/widget"
	"github.com/igannytskyi/iflow/internal/fswatch"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/method/ledger"
	"github.com/igannytskyi/iflow/internal/method/meta"
	"github.com/igannytskyi/iflow/internal/screen/workspace"
	"github.com/igannytskyi/iflow/internal/service"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// What a project can have on view besides one of its changes: its run,
// whatever folder that ends up writing to, or a new intent being written.
// Nothing selected is the project's overview.
const (
	runKey = "\x00run"
	newKey = "\x00new"
)

// project is one estate the workbench works on, and everything it remembers
// about it. Each has its own run, which goes on while another is looked at.
type project struct {
	path, name string
	// site is the service the project is at, which carries its runs.
	site *site
	// kept is the copy of the project's changes the window reads, where
	// the service is on another machine; nil where they are on this one.
	kept *workspace.Kept
	// visiting says the project is on view only for a run the service
	// carries in it — the bench's copy of an estate — not kept among the
	// person's projects.
	visiting bool
	// notes is what the person wrote on the lines of each change's diff
	// while they judged it, by the change's folder, until it is sent back
	// with them; noting is the line one is being written on.
	notes  map[string][]meta.LineNote
	noting noting
	// unit is the unit the execution's window shows: "" for the one at
	// work, or the last.
	unit string

	ws      *workspace.Workspace
	order   []*workspace.Change // the changes, newest first
	led     *ledger.Ledger
	checked atomic.Pointer[atomic.Int64] // how many changes the gate's latest pass has answered for
	estate  atomic.Pointer[estateFacts]
	// showDone shows the tasks that landed, which are folded away.
	showDone bool
	// foundation is one of areas 7 to 13 opened from the overview, or 0.
	foundation int
	// filter is which tasks the overview lists: "", "active" or "landed".
	filter  string
	stale   atomic.Bool // the workspace is to be read again
	pending atomic.Pointer[loaded]
	// running is every change a live process is carrying now, wherever it
	// was started, as the watcher last saw it; watched says it watches.
	atWork  atomic.Pointer[map[string]bool]
	watched atomic.Bool
	// arbiters says, for the framework's own project, whether its arbiters
	// are being run against the framework as it is now: "" when not.
	arbiters atomic.Pointer[string]
	// verifying is set while the service is asked about the arbiters: one
	// asking at a time.
	verifying atomic.Bool

	run  carriedRun
	live *workspace.Change // what the run has written so far
	seen int               // steps seen when live was last read
	// failed is what the service last said when asked about the run, for
	// the window to show.
	failed atomic.Pointer[string]

	area  int             // the node of the path opened under the graph
	nodeH int             // how tall the graph's nodes are drawn
	nextH int             // the tallest node drawn this frame
	item  *workspace.Item // an artifact asked to be opened, taken into the task's windows
	// windows is how each task's windows stand, by the key the task is
	// selected by; openedFor is the question the specification was last
	// opened for, so that it opens once each question.
	windows   map[string]*windows
	openedFor string
	// handedView is what one agent was handed, open in the panel beside the
	// task: a path inside the change's folder.
	handedView string
	open       map[string]bool // units whose every step is shown
	task       widget.Editor
	describing atomic.Bool
	// describeErr is why the specification could not be written, told from
	// the goroutine that asked.
	describeErr atomic.Pointer[string]
	// editing is the change whose description is open for its person to
	// change, docEdit the text, editLoaded the file it was read from.
	editing, editLoaded string
	docEdit             widget.Editor
	// lookedAway is the question the person chose another phase than its
	// own while it was asked.
	lookedAway string
	// closing is the change whose closing is being written, and why.
	closing  string
	closeWhy widget.Editor
	// settles are escalations the next task typed is meant to close.
	settles []string
	ground  widget.Editor
	// resolving is the matter whose way out is being written, as the task's
	// folder and the escalation; resolveMode which way; resolveText the
	// words, resolveErr what stopped it.
	resolving, resolveMode, resolveErr string
	resolveText                        widget.Editor

	// talk is the project's conversations with a model, one per task.
	talk talk

	selected string // the task on view: a change's folder, or runKey; "" is the newest
}

// closeTop closes at most one of the project's open layers, topmost first:
// the open object, then the open handover, then the open foundation page.
// It reports whether a layer was closed. The settings page is outside its
// authority: it is UI state, not the project's.
func (p *project) closeTop() bool {
	switch {
	case p.item != nil:
		p.item = nil
		return true
	case p.handedView != "":
		p.handedView = ""
		return true
	case p.foundation != 0:
		p.foundation = 0
		return true
	}
	return false
}

func newProject(t *site, path string) *project {
	p := &project{path: path, name: filepath.Base(path), site: t, area: 1, open: map[string]bool{}}
	if t.remote() {
		p.kept = &workspace.Kept{Project: path, Within: t.copy()}
	}
	p.task.Submit = true
	p.ground.SingleLine = false
	return p
}

// load reads the project's changes and asks the gate about them, drawing
// each answer as it arrives.
func (u *UI) load(p *project) { u.take(p, u.read(p)) }

// reload reads a project again beside the window, which takes what was read
// in the frame after it is ready: a frame never waits for a disk.
func (u *UI) reload(p *project) {
	go func() {
		p.pending.Store(u.read(p))
		u.invalidate()
	}()
}

// loaded is a project as read from disk, ready for the window to take.
type loaded struct {
	ws    *workspace.Workspace
	order []*workspace.Change
	led   *ledger.Ledger
}

func (u *UI) read(p *project) *loaded {
	f := p.files()
	ws, err := workspace.OpenFrom(f, u.model, filepath.Join(p.path, "changes"))
	if err != nil {
		ws, _ = workspace.Open(u.model)
	}
	led, _ := ledger.ReadFrom(f, p.path)
	return &loaded{ws, newestFirst(f, ws.Changes), led}
}

// watch looks at a project's changes whenever the system says something
// under them moved — about ten milliseconds after — and once a second,
// beside the window: a run started
// anywhere — a terminal, another window — moves what is on disk, and the
// window reads it again; which changes are being carried now is kept for
// the frame to read without touching the disk.
func (u *UI) watch(p *project) {
	if p.watched.Swap(true) {
		return
	}
	if p.kept != nil {
		u.watchRemote(p)
		return
	}
	changes := filepath.Join(p.path, "changes")
	moved := make(chan struct{}, 1)
	w, err := fswatch.New(changes, nil, func() {
		select {
		case moved <- struct{}{}:
		default: // a look is already due, and sees this too
		}
	})
	go func() {
		if err == nil {
			defer w.Close()
		}
		// Once a second all the same: a run whose process died moves no
		// file, and is seen to have stopped only by looking.
		every := time.NewTicker(u.bounds().Screen.Looked.D())
		defer every.Stop()
		var last string
		for {
			var sig strings.Builder
			running := map[string]bool{}
			dirs, _ := filepath.Glob(filepath.Join(changes, "*"))
			for _, d := range dirs {
				entries, _ := os.ReadDir(d)
				for _, e := range entries {
					if info, err := e.Info(); err == nil {
						fmt.Fprintf(&sig, "%s/%s:%d:%d;", d, e.Name(), info.Size(), info.ModTime().UnixNano())
					}
				}
				if artifact.Running(d) {
					running[d] = true
				}
			}
			p.atWork.Store(&running)
			if s := sig.String(); s != last {
				if last != "" {
					p.stale.Store(true)
				}
				last = s
				u.invalidate()
			}
			select {
			case <-u.ctx.Done():
				return
			case <-moved:
			case <-every.C:
			}
		}
	}()
}

// verify runs the framework's own arbiters beside the window when the
// project is the framework and its code has moved since they last passed:
// R22 holds every landing until what judges the framework passes against it
// as it is now, and the window makes that run rather than only asking for
// it. One run at a time; the project is read again when it ends.
func (u *UI) verify(p *project) {
	// A failure said stays said: the arbiters are not run again on every
	// reading of the project.
	svc, path := p.site.client(), p.path
	if svc == nil || p.arbiters.Load() != nil || !p.verifying.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer p.verifying.Store(false)
		st, err := svc.Framework(u.ctx, path)
		if err != nil || !st.Framework || st.Verified {
			return
		}
		running := "the framework's own tests are running against it as it is now (R22)"
		p.arbiters.Store(&running)
		u.invalidate()
		if err := svc.Verify(u.ctx, path); err != nil {
			msg := err.Error()
			p.arbiters.Store(&msg)
		} else {
			p.arbiters.Store(nil)
		}
		p.stale.Store(true)
		u.invalidate()
	}()
}

// files is where the project's changes are read: its copy, or the disk.
func (p *project) files() artifact.Files {
	if p.kept != nil {
		return p.kept.Within
	}
	return artifact.Disk
}

// at says whether a live process is carrying the change in dir now.
func (p *project) at(dir string) bool {
	if p.kept != nil {
		return p.kept.Running(dir)
	}
	m := p.atWork.Load()
	return m != nil && (*m)[dir]
}

// take puts what was read in place, on the window's goroutine, and asks the
// gate and the estate about it beside the window.
func (u *UI) take(p *project, l *loaded) {
	u.watch(p)
	u.verify(p)
	p.ws, p.order, p.led = l.ws, l.order, l.led
	u.docs.bump()
	go func() {
		p.estate.Store(u.readEstate(p))
		u.invalidate()
	}()
	// Each pass counts for itself: one begun before this reading, and not
	// yet done, adds its answers to its own count, not to this one's.
	checked := new(atomic.Int64)
	p.checked.Store(checked)
	ws := l.ws
	check := func(ctx context.Context, dir string) (protocol.Report, error) {
		svc, err := p.site.service()
		if err != nil {
			return protocol.Report{}, err
		}
		return svc.Check(ctx, dir)
	}
	go ws.Check(u.ctx, check, u.parallel, func(*workspace.Change) {
		checked.Add(1)
		u.invalidate()
	})
}

// checkedCount is how many changes the gate's latest pass has answered for.
func (p *project) checkedCount() int {
	if n := p.checked.Load(); n != nil {
		return int(n.Load())
	}
	return 0
}

// view is the project's run as it stands, or nothing.
func (p *project) view() (service.State, bool) {
	if p.run == nil {
		return service.State{}, false
	}
	return p.run.View(), true
}

// running reports whether a task is under way and not finished.
func (p *project) running() bool {
	v, ok := p.view()
	return ok && !v.Finished
}

// state is how the project stands, in one word, for the list of projects.
func (p *project) state() string {
	v, ok := p.view()
	switch {
	case !ok:
		return "idle"
	case v.Question != "":
		return "waiting for you"
	case !v.Finished:
		return "working"
	case v.Areas[6] == protocol.Done:
		return "landed"
	}
	return "stopped"
}

// start has the service carry a task along the path, and shows its run.
func (u *UI) start(p *project, statement string) {
	statement = strings.TrimSpace(statement)
	if statement == "" || p.site.client() == nil || p.running() {
		return
	}
	settles := p.settles
	p.settles = nil
	if err := u.begin(p, 1, func(ctx context.Context, svc *service.Client) (string, error) {
		return svc.Start(ctx, protocol.StartParams{Project: p.path, Statement: statement, Settles: settles})
	}); err != nil {
		p.failed.Store(new(err.Error()))
	}
}

// refresh rereads what the run has written when the run has moved, and
// follows the run to the area it is in.
func (p *project) refresh(v service.State) {
	if p.live != nil && p.live.Unreadable != "" {
		// A change that will not read is never read again from disk: it
		// keeps the reason it was read with, and builds nothing new.
		return
	}
	if v.Dir == "" || (len(v.Steps) == p.seen && p.live != nil) {
		return
	}
	following := p.area == current(v, p.seen)
	p.seen = len(v.Steps)
	if c, err := artifact.LoadFrom(p.files(), v.Dir); err == nil && c != nil {
		p.live = workspace.BuildFrom(p.files(), c)
		if p.item != nil {
			if it := p.live.Item(p.item.ID); it != nil && it.Kind == p.item.Kind {
				p.item = it
			}
		}
	}
	if following {
		p.area = current(v, len(v.Steps))
	}
}

// current is the area the run is in: the last one working, waiting or
// stopped, or the last one done.
func current(v service.State, _ int) int {
	n := 1
	for i := 1; i <= 6; i++ {
		switch v.Areas[i] {
		case protocol.Working, protocol.Waiting, protocol.Failed:
			return i
		case protocol.Done:
			n = min(i+1, 6)
		}
	}
	return n
}

// newestFirst orders changes by the day their records last moved, and
// within a day by when their folders did.
func newestFirst(f artifact.Files, cs []*workspace.Change) []*workspace.Change {
	at := make(map[*workspace.Change]time.Time, len(cs))
	for _, c := range cs {
		if st, err := f.Stat(c.Change.Dir); err == nil {
			at[c] = st.ModTime()
		}
	}
	out := slices.Clone(cs)
	slices.SortStableFunc(out, func(a, b *workspace.Change) int {
		return cmp.Or(cmp.Compare(b.Change.MovedOn(), a.Change.MovedOn()), at[b].Compare(at[a]))
	})
	return out
}

// shown is the task on view, whether a run of this session or a change
// carried before: what it wrote, how each area stands, what it cost.
type shown struct {
	c      *workspace.Change // nil while a run has written nothing yet
	v      service.State     // the run, when live
	live   bool
	status [7]protocol.Status
	costs  []artifact.Cost
	// running is a change being carried now by a run this window did not
	// start: from a terminal, or another window.
	running bool
}

// shownOf is the task a project has on view, if it has any.
func (p *project) shownOf() (shown, bool) {
	if p.run != nil {
		v := p.run.View()
		if p.selected == runKey || (v.Dir != "" && p.selected == v.Dir) {
			p.refresh(v)
			// What the run has cost so far is what its folder records.
			s := shown{c: p.live, v: v, live: true, status: v.Areas}
			if p.live != nil {
				s.costs = p.live.Costs
			}
			return s, true
		}
	}
	for _, c := range p.order {
		if c.Change.Dir == p.selected {
			s := shown{c: c, costs: c.Costs, running: p.at(c.Change.Dir)}
			for n := 1; n <= 6; n++ {
				s.status[n] = statusOf(c, n)
			}
			return s, true
		}
	}
	return shown{}, false
}

// statusOf is how an area of a change carried before stands.
func statusOf(c *workspace.Change, n int) protocol.Status {
	if closed, _ := c.Closed(); !closed && n == c.Change.StoppedIn() {
		return protocol.Failed
	}
	if n > c.Reached() {
		return protocol.Idle
	}
	for _, it := range c.InArea(n) {
		for _, f := range it.Findings {
			if f.Severity == protocol.Fail {
				return protocol.Failed
			}
		}
	}
	return protocol.Done
}

// title is what the task was for, in a line.
func (s shown) title() string {
	if s.live && s.v.Statement != "" {
		return s.v.Statement
	}
	if s.c != nil {
		return taskTitle(s.c)
	}
	return ""
}

// state is how the task stands, in a word or two.
func (s shown) state(p *project) string {
	if s.c != nil && s.c.Unreadable != "" {
		return stateUnreadable
	}
	if s.c != nil && !(s.live && !s.v.Finished) {
		if closed, _ := s.c.Closed(); closed {
			return "closed"
		}
	}
	if s.live {
		return p.state()
	}
	if s.c != nil && s.running {
		return "working"
	}
	// How a task stands is how far it went: landed, or not. What the gate
	// says of it now — by rules that may be newer than the task — is shown
	// beside it, and does not unmake a landing.
	if s.c != nil && s.c.Reached() == 6 {
		return "landed"
	}
	return "stopped"
}

// show puts a task on view, at the area it got to. It reads what the gate
// found of the change, which the workspace's check writes as it answers:
// it is called while the workspace is held, as a frame holds it.
func (p *project) show(sel string, c *workspace.Change) {
	p.selected, p.item = sel, nil
	p.area = 1
	if c != nil {
		p.area = max(1, min(c.Reached(), 6))
		for n := 1; n <= 6; n++ {
			if statusOf(c, n) == protocol.Failed {
				p.area = n
				break
			}
		}
	}
}

// close records that a person closed a change that will not be finished,
// and why — appended to its record, never deleting anything — and reads
// the project again.
func (u *UI) close(p *project, c *workspace.Change, why string) error {
	svc, err := p.site.service()
	if err != nil {
		return err
	}
	if err := svc.CloseChange(u.ctx, c.Change.Dir, why); err != nil {
		return err
	}
	if p.run != nil {
		if v := p.run.View(); v.Finished && v.Dir == c.Change.Dir {
			p.run, p.live = nil, nil
		}
	}
	p.closing, p.selected, p.item = "", "", nil
	p.closeWhy.SetText("")
	p.stale.Store(true)
	u.invalidate()
	return nil
}

// stateUnreadable is the state of a change whose documents could not be read
// as a change: it carries the reason it could not be read, and none of the
// objects it would otherwise have carried.
const stateUnreadable = "unreadable"
