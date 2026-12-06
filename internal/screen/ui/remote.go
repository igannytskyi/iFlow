package ui

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"time"

	"github.com/igannytskyi/iflow/internal/method/meta"
	"github.com/igannytskyi/iflow/internal/service"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// carriedRun is a run as the window holds it: what it shows of the run,
// and what the person can answer it. The service's is a remoteRun; a test
// holds one still at a view of its own, with no service, model or executor.
type carriedRun interface {
	View() service.State
	Accept()
	Refuse(why string, notes []meta.LineNote)
	Stop()
}

// remoteRun is a run the service carries, as the window was last told it.
// The window holds it as any screen does: by its id, through the protocol.
type remoteRun struct {
	ctx    context.Context
	client *service.Client
	id     string
	// failed is what the service said when the window asked it something,
	// for the window to show.
	failed func(error)
}

// View is the run as the window was last told it.
func (r *remoteRun) View() service.State {
	s, _ := r.client.Run(r.id)
	return s
}

// Accept answers the question the run waits on, yes. The window does not
// wait for the service to take it: what the run does next it is told.
func (r *remoteRun) Accept() { go r.do(func() error { return r.client.Accept(r.ctx, r.id) }) }

// Refuse answers it no, with why and the notes on the change's lines.
func (r *remoteRun) Refuse(why string, notes []meta.LineNote) {
	go r.do(func() error { return r.client.Refuse(r.ctx, r.id, why, notes) })
}

// Stop asks the service to stop the run.
func (r *remoteRun) Stop() { go r.do(func() error { return r.client.Stop(r.ctx, r.id) }) }

func (r *remoteRun) do(call func() error) {
	if err := call(); err != nil && r.failed != nil {
		r.failed(err)
	}
}

// begin starts a run in the service of p by call, and gives it to p.
func (u *UI) begin(p *project, area int, call func(ctx context.Context, svc *service.Client) (string, error)) error {
	svc, err := p.site.service()
	if err != nil {
		return err
	}
	id, err := call(u.ctx, svc)
	if err != nil {
		return err
	}
	u.attach(p, svc, id)
	p.area = area
	return nil
}

// attach gives p the run id its service carries, through svc, on view as
// its task.
func (u *UI) attach(p *project, svc *service.Client, id string) {
	p.run = &remoteRun{ctx: u.ctx, client: svc, id: id, failed: func(err error) {
		p.failed.Store(new(err.Error()))
		u.invalidate()
	}}
	p.live, p.seen, p.item, p.selected = nil, 0, nil, runKey
	p.failed.Store(nil)
	u.runsMu.Lock()
	if u.runOf == nil {
		u.runOf = map[runRef]*project{}
	}
	u.runOf[runRef{p.site, id}] = p
	u.runsMu.Unlock()
}

// carried is a run the service carries that this window did not start —
// from a terminal, the bench, another screen — and the project's name, as
// the service names it.
type carried struct {
	run  protocol.RunSummary
	name string
}

// overhear asks the service t, now and every few seconds, for the runs it
// carries, and watches each the window does not hold yet; intake gives it
// a project. A window shows every run a service carries, not only those it
// started. When the service ends — a new build replaced it — the window
// connects to the one after it, which carries the runs on.
func (u *UI) overhear(t *site, c *service.Client) {
	for {
		u.listRuns(t, c)
		select {
		case <-u.ctx.Done():
			return
		case <-c.Done():
			for {
				select {
				case <-u.ctx.Done():
					return
				case <-time.After(u.bounds().Screen.Redial.D()):
				}
				if next, err := t.Connect(func(run string) { u.moved(t, run) }); err == nil {
					c = next
					break
				}
			}
			select {
			case t.redialed <- c:
				u.invalidate()
			case <-u.ctx.Done():
				return
			}
		case <-time.After(u.bounds().Screen.Relist.D()):
		}
	}
}

// takeRedialed takes, on the frame's goroutine, each connection made anew:
// the runs held through the old one that had not finished are let go, and
// the service after it, which carries them on, is asked for them again.
func (u *UI) takeRedialed() {
	for _, t := range u.sites {
		var c *service.Client
		select {
		case c = <-t.redialed:
		default:
			continue
		}
		t.connected(c)
		u.askChoice(t)
		u.runsMu.Lock()
		for r, p := range u.runOf {
			if r.s != t {
				continue
			}
			if p.run != nil && !p.run.View().Finished {
				p.run = nil
			}
			delete(u.runOf, r)
		}
		u.runsMu.Unlock()
	}
}

func (u *UI) listRuns(t *site, c *service.Client) {
	runs, err := c.Runs(u.ctx)
	if err != nil {
		return
	}
	var found []carried
	for _, r := range runs {
		u.runsMu.Lock()
		_, held := u.runOf[runRef{t, r.Run}]
		u.runsMu.Unlock()
		if held || r.Finished || r.Project == "" {
			continue
		}
		if err := c.Watch(u.ctx, r.Run); err != nil {
			continue
		}
		found = append(found, carried{run: r, name: filepath.Base(r.Project)})
	}
	if len(found) == 0 {
		return
	}
	if ps, err := c.Projects(u.ctx); err == nil {
		for i := range found {
			if j := slices.IndexFunc(ps, func(p protocol.Project) bool { return p.Path == found[i].run.Project }); j >= 0 {
				found[i].name = ps[j].Name
			}
		}
	}
	select {
	case t.found <- found: // taken by the next frame; until then, nothing new is asked
		u.invalidate()
	case <-u.ctx.Done():
	}
}

// takeCarried gives each run found its project — one the window has at
// the run's service, or one of its own for the run alone, not kept among
// the person's — on the frame's goroutine. A project already on a run of
// its own keeps it.
func (u *UI) takeCarried() {
	for _, t := range u.sites {
		var found []carried
		select {
		case found = <-t.found:
		default:
			continue
		}
		svc := t.client()
		if svc == nil {
			continue
		}
		for _, c := range found {
			p := u.projectAt(c.run.Project)
			had := p != nil
			if had && p.site != t {
				continue // a folder of another service's: not this run's project
			}
			if !had {
				p = u.place(newProject(t, c.run.Project))
				p.name, p.visiting = c.name, true
				u.load(p)
			}
			if p.run != nil && !p.run.View().Finished {
				continue
			}
			// A project the person has open on a task of its own stays on it:
			// the run is there for them to choose.
			was, item := p.selected, p.item
			u.attach(p, svc, c.run.Run)
			if had && was != "" {
				p.selected, p.item = was, item
			} else {
				p.area = current(p.run.View(), 0)
			}
		}
	}
}

// moved is told, on the client's goroutine, that a run of the service t
// moved: the window is drawn again, a run that ended has its project read
// again, for what it wrote last, and the person is told by the system what
// a run waits for them for, or how it ended, when the window is not the
// one they look at.
func (u *UI) moved(t *site, run string) {
	ref := runRef{t, run}
	u.runsMu.Lock()
	p := u.runOf[ref]
	u.runsMu.Unlock()
	if c := t.client(); c != nil {
		if s, ok := c.Run(run); ok {
			if p != nil && s.Finished {
				p.stale.Store(true)
			}
			// Told once each, looked at or not: what the window showed the
			// person is not told them again when they look away.
			if news := u.told.News(ref.String(), s); news != "" && !u.focused.Load() {
				go func() { _ = u.post(u.ctx, "iflow — "+news, s.Statement, ref.String()) }()
			}
		}
	}
	u.invalidate()
}

// settlesOf is the escalations a run is to close: the one named, if any.
func settlesOf(ref string) []string {
	if ref == "" {
		return nil
	}
	return []string{ref}
}

// errNoService is why nothing can be carried from the window: the service
// that carries runs could not be reached.
func errNoService(why string) error {
	return errors.New("the service that carries runs could not be reached (" + why + "), so nothing can be carried from here")
}

// askChoice asks the service t, beside the window, what a run started now
// would be carried with.
func (u *UI) askChoice(t *site) {
	svc, err := t.service()
	if err != nil {
		t.modelsNote.Store(new(err.Error()))
		return
	}
	go func() {
		ch, err := svc.Choice(u.ctx)
		if err != nil {
			t.modelsNote.Store(new(err.Error()))
		} else {
			t.carriedWith.Store(&ch)
			t.modelsNote.Store(nil)
		}
		u.invalidate()
	}()
}
