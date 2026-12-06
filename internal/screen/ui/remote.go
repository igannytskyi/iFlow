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

// begin starts a run in the service by call, and gives it to p.
func (u *UI) begin(p *project, area int, call func(ctx context.Context) (string, error)) error {
	if u.client == nil {
		return errNoService(u.serviceErr)
	}
	id, err := call(u.ctx)
	if err != nil {
		return err
	}
	u.attach(p, id)
	p.area = area
	return nil
}

// attach gives p the service's run id, on view as its task.
func (u *UI) attach(p *project, id string) {
	p.run = &remoteRun{ctx: u.ctx, client: u.client, id: id, failed: func(err error) {
		p.failed.Store(new(err.Error()))
		u.invalidate()
	}}
	p.live, p.seen, p.item, p.selected = nil, 0, nil, runKey
	p.failed.Store(nil)
	u.runsMu.Lock()
	if u.runOf == nil {
		u.runOf = map[string]*project{}
	}
	u.runOf[id] = p
	u.runsMu.Unlock()
}

// carried is a run the service carries that this window did not start —
// from a terminal, the bench, another screen — and the project's name, as
// the service names it.
type carried struct {
	run  protocol.RunSummary
	name string
}

// overhear asks the service, now and every few seconds, for the runs it
// carries, and watches each the window does not hold yet; intake gives it
// a project. A window shows every run the service carries, not only those
// it started. When the service ends — a new build replaced it — the window
// connects to the one after it, which carries the runs on.
func (u *UI) overhear(c *service.Client, connect func(func(string)) (*service.Client, error)) {
	for {
		u.listRuns(c)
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
				if next, err := connect(u.moved); err == nil {
					c = next
					break
				}
			}
			select {
			case u.redialed <- c:
				u.invalidate()
			case <-u.ctx.Done():
				return
			}
		case <-time.After(u.bounds().Screen.Relist.D()):
		}
	}
}

// takeRedialed takes, on the frame's goroutine, a connection made anew:
// the runs held through the old one that had not finished are let go, and
// the service after it, which carries them on, is asked for them again.
func (u *UI) takeRedialed() {
	var c *service.Client
	select {
	case c = <-u.redialed:
	default:
		return
	}
	u.client, u.serviceErr = c, ""
	u.svc.Store(c)
	u.askChoice()
	u.runsMu.Lock()
	for id, p := range u.runOf {
		if p.run != nil && !p.run.View().Finished {
			p.run = nil
		}
		delete(u.runOf, id)
	}
	u.runsMu.Unlock()
}

func (u *UI) listRuns(c *service.Client) {
	runs, err := c.Runs(u.ctx)
	if err != nil {
		return
	}
	var found []carried
	for _, r := range runs {
		u.runsMu.Lock()
		_, held := u.runOf[r.Run]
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
	case u.found <- found: // taken by the next frame; until then, nothing new is asked
		u.invalidate()
	case <-u.ctx.Done():
	}
}

// takeCarried gives each run found its project — one the window has, or
// one of its own for the run alone, not kept among the person's — on the
// frame's goroutine. A project already on a run of its own keeps it.
func (u *UI) takeCarried() {
	var found []carried
	select {
	case found = <-u.found:
	default:
		return
	}
	for _, c := range found {
		i := slices.IndexFunc(u.projects, func(p *project) bool { return p.path == c.run.Project })
		var p *project
		if i >= 0 {
			p = u.projects[i]
		} else {
			p = newProject(c.run.Project)
			p.name, p.visiting = c.name, true
			u.projects = append(u.projects, p)
			u.load(p)
		}
		if p.run != nil && !p.run.View().Finished {
			continue
		}
		// A project the person has open on a task of its own stays on it:
		// the run is there for them to choose.
		was, item := p.selected, p.item
		u.attach(p, c.run.Run)
		if i >= 0 && was != "" {
			p.selected, p.item = was, item
		} else {
			p.area = current(p.run.View(), 0)
		}
	}
}

// moved is told, on the client's goroutine, that a run moved: the window is
// drawn again, a run that ended has its project read again, for what it
// wrote last, and the person is told by the system what a run waits for
// them for, or how it ended, when the window is not the one they look at.
func (u *UI) moved(run string) {
	u.runsMu.Lock()
	p := u.runOf[run]
	u.runsMu.Unlock()
	if u.client != nil {
		if s, ok := u.client.Run(run); ok {
			if p != nil && s.Finished {
				p.stale.Store(true)
			}
			// Told once each, looked at or not: what the window showed the
			// person is not told them again when they look away.
			if news := u.told.News(run, s); news != "" && !u.focused.Load() {
				go func() { _ = u.post(u.ctx, "iflow — "+news, s.Statement, run) }()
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

// service is the client the window asks of the service, or why there is
// none.
func (u *UI) service() (*service.Client, error) {
	if u.client == nil {
		return nil, errNoService(u.serviceErr)
	}
	return u.client, nil
}

// check is what the gate finds in the change in dir, as the service says.
func (u *UI) check(ctx context.Context, dir string) (protocol.Report, error) {
	svc, err := u.service()
	if err != nil {
		return protocol.Report{}, err
	}
	return svc.Check(ctx, dir)
}

// askChoice asks the service, beside the window, what a run started now
// would be carried with.
func (u *UI) askChoice() {
	svc, err := u.service()
	if err != nil {
		u.modelsNote.Store(new(err.Error()))
		return
	}
	go func() {
		ch, err := svc.Choice(u.ctx)
		if err != nil {
			u.modelsNote.Store(new(err.Error()))
		} else {
			u.carriedWith.Store(&ch)
			u.modelsNote.Store(nil)
		}
		u.invalidate()
	}()
}
