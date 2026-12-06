package ui

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/screen/workspace"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// A service on another machine — a server — carries the runs of projects
// that are its own, there. The window shows them as it shows a project
// here: it keeps a copy of each one's changes, brought to how they stand
// there whenever they move, and reads it as it reads its own disk, with the
// paths they have there. What it asks about rather than reads — a diff, an
// agent's trace, what the estate says — it asks the service.

// remote says whether the service is on another machine.
func (u *UI) remote() bool { return u.copies != "" }

// openRemote opens the projects the service keeps, the one left open last
// shown.
func (u *UI) openRemote(s *settings) {
	if u.client == nil {
		return
	}
	ctx, cancel := context.WithTimeout(u.ctx, u.bounds().Screen.Notice.D())
	defer cancel()
	ps, err := u.client.Projects(ctx)
	if err != nil {
		u.serviceErr = err.Error()
		return
	}
	for _, sp := range ps {
		p := u.newRemoteProject(sp.Path)
		u.projects = append(u.projects, p)
		u.load(p)
		if sp.Path == s.Open || u.cur == nil {
			u.cur = p
		}
	}
	u.restoreTabs()
}

// newRemoteProject is a project of the service's, read from its copy.
func (u *UI) newRemoteProject(path string) *project {
	p := newProject(path)
	p.kept = &workspace.Kept{Project: path, Within: u.copyWithin()}
	return p
}

// copyWithin is where the copies are, the service's paths mapped into it.
func (u *UI) copyWithin() artifact.Copy {
	return artifact.Copy{From: string(filepath.Separator), To: u.copies}
}

// added is what the service answered when a project was added to it.
type added struct {
	path string
	err  error
}

// addRemote asks the service to add what the person typed — a folder on
// its machine, or a repository's URL, which it clones — beside the window.
func (u *UI) addRemote(text string) {
	text = strings.TrimSpace(text)
	if text == "" || u.client == nil {
		return
	}
	params := protocol.AddParams{Path: text}
	if strings.Contains(text, "://") || strings.HasPrefix(text, "git@") {
		params = protocol.AddParams{URL: text}
	}
	svc := u.client
	u.addFail = ""
	go func() {
		ctx, cancel := context.WithTimeout(u.ctx, u.bounds().Service.Filled().Start.D()+time.Minute)
		defer cancel()
		p, err := svc.AddProject(ctx, params)
		u.added <- added{path: p.Path, err: err}
		u.invalidate()
	}()
}

// takeAdded opens a project the service added, or says why it did not.
func (u *UI) takeAdded() {
	select {
	case a := <-u.added:
		if a.err != nil {
			u.addFail = a.err.Error()
			return
		}
		u.adding.SetText("")
		u.typing, u.addFail = false, ""
		if i := slices.IndexFunc(u.projects, func(p *project) bool { return p.path == a.path }); i >= 0 {
			u.select_(u.projects[i])
			return
		}
		p := u.newRemoteProject(a.path)
		u.projects = append(u.projects, p)
		u.load(p)
		u.select_(p)
	default:
	}
}

// watchRemote keeps a project's copy current: once in every look, it is
// brought to how the project stands at the service, and read again where
// anything moved. Which changes are carried now, the service says.
func (u *UI) watchRemote(p *project) {
	go func() {
		every := time.NewTicker(u.bounds().Screen.Looked.D())
		defer every.Stop()
		for {
			if svc := u.svc.Load(); svc != nil {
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
