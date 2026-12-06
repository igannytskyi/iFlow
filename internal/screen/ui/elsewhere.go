package ui

import (
	"context"
	"strings"
	"time"

	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// A service on another machine — a server — carries the runs of projects
// that are its own, there. The window shows them as it shows a project
// here: it keeps a copy of each one's changes, brought to how they stand
// there whenever they move, and reads it as it reads its own disk, with the
// paths they have there. What it asks about rather than reads — a diff, an
// agent's trace, what the estate says — it asks the service.

// openRemote opens the projects the server's service t keeps.
func (u *UI) openRemote(t *site, s *settings) {
	svc := t.client()
	if svc == nil {
		return
	}
	ctx, cancel := context.WithTimeout(u.ctx, u.bounds().Screen.Notice.D())
	defer cancel()
	ps, err := svc.Projects(ctx)
	if err != nil {
		t.why.Store(new(err.Error()))
		return
	}
	for _, sp := range ps {
		if u.projectAt(sp.Path) != nil {
			continue // a folder of another service's with the same path: one is shown
		}
		p := u.place(newProject(t, sp.Path))
		u.load(p)
		if sp.Path == s.Open || u.cur == nil {
			u.cur = p
		}
	}
}

// added is what the service answered when a project was added to it.
type added struct {
	path string
	err  error
}

// addRemote asks the server's service t to add what the person typed — a
// folder on its machine, or a repository's URL, which it clones — beside
// the window.
func (u *UI) addRemote(t *site, text string) {
	text = strings.TrimSpace(text)
	svc := t.client()
	if text == "" || svc == nil {
		return
	}
	params := protocol.AddParams{Path: text}
	if strings.Contains(text, "://") || strings.HasPrefix(text, "git@") {
		params = protocol.AddParams{URL: text}
	}
	t.addFail = ""
	go func() {
		ctx, cancel := context.WithTimeout(u.ctx, u.bounds().Service.Filled().Start.D()+time.Minute)
		defer cancel()
		p, err := svc.AddProject(ctx, params)
		t.added <- added{path: p.Path, err: err}
		u.invalidate()
	}()
}

// takeAdded opens each project a server's service added, or says why it
// did not.
func (u *UI) takeAdded() {
	for _, t := range u.sites {
		select {
		case a := <-t.added:
			if a.err != nil {
				t.addFail = a.err.Error()
				continue
			}
			if p := u.projectAt(a.path); p != nil {
				if p.site != t {
					t.addFail = a.path + " is a project of " + p.site.Name + "'s already"
					continue
				}
				u.adding.SetText("")
				u.addingTo, t.addFail = nil, ""
				u.select_(p)
				continue
			}
			u.adding.SetText("")
			u.addingTo, t.addFail = nil, ""
			p := u.place(newProject(t, a.path))
			u.load(p)
			u.select_(p)
		default:
		}
	}
}

// watchRemote keeps a project's copy current: once in every look, it is
// brought to how the project stands at its service, and read again where
// anything moved. Which changes are carried now, the service says.
func (u *UI) watchRemote(p *project) {
	go func() {
		every := time.NewTicker(u.bounds().Screen.Looked.D())
		defer every.Stop()
		for {
			if svc := p.site.client(); svc != nil {
				if moved, err := p.kept.Sync(u.ctx, svc); err == nil && moved {
					p.stale.Store(true)
					u.invalidate()
				}
			}
			select {
			case <-u.ctx.Done():
				return
			case <-every.C:
			}
		}
	}()
}
