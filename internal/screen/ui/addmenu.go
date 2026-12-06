package ui

import (
	"context"
	"strings"
	"time"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// addMode is what the + beside a service has open: the menu of ways to add
// a project, or the field one of them is typed in.
type addMode int

const (
	addMenu   addMode = iota // the ways to add a project, and a server's repositories
	addURL                   // a repository's URL, which the service clones
	addFolder                // a folder of this machine's, typed where no chooser can be called
	addNew                   // the name of a new project, which the service makes
)

// repos is what a service said of the repositories its GitHub token
// reaches: the list, or why there is none.
type repos struct {
	list []protocol.Repository
	err  string
}

// choose opens the menu of ways to add a project to the service t, and asks
// a server's service which repositories it can clone; asked again, it
// closes it.
func (u *UI) choose(t *site) {
	if u.addingTo == t {
		u.closeAdding()
		return
	}
	u.addingTo, u.addMode, t.addFail, u.focusPath = t, addMenu, "", t.remote()
	u.repoQuery.SetText("")
	if t.remote() && t.repoList == nil {
		u.askRepos(t)
	}
}

// closeAdding closes the menu, and the field, of whichever service has it
// open, keeping nothing typed.
func (u *UI) closeAdding() {
	u.addingTo = nil
	u.adding.SetText("")
	u.repoQuery.SetText("")
}

// askRepos asks t's service which repositories its token reaches, beside
// the window.
func (u *UI) askRepos(t *site) {
	svc := t.client()
	if svc == nil {
		t.repoList = &repos{err: "not connected"}
		return
	}
	t.repoList = &repos{}
	t.asking = true
	go func() {
		ctx, cancel := context.WithTimeout(u.ctx, u.bounds().Service.Filled().Start.D())
		defer cancel()
		list, err := svc.Repositories(ctx)
		r := repos{list: list}
		if err != nil {
			r.err = err.Error()
		}
		t.reposFound <- r
		u.invalidate()
	}()
}

// takeRepos takes what each service said of its repositories.
func (u *UI) takeRepos() {
	for _, t := range u.sites {
		select {
		case r := <-t.reposFound:
			t.repoList, t.asking = &r, false
		default:
		}
	}
}

// reposMatching is every repository whose name holds what was typed, whatever
// its case.
func reposMatching(list []protocol.Repository, typed string) []protocol.Repository {
	typed = strings.ToLower(strings.TrimSpace(typed))
	if typed == "" {
		return list
	}
	var out []protocol.Repository
	for _, r := range list {
		if strings.Contains(strings.ToLower(r.Name), typed) {
			out = append(out, r)
		}
	}
	return out
}

// addBy asks t's service to add a project: a folder there, or a repository
// it clones.
func (u *UI) addBy(t *site, p protocol.AddParams) {
	svc := t.client()
	if svc == nil {
		t.addFail = t.Name + " is not connected"
		return
	}
	t.addFail, t.cloning = "", p.URL
	go func() {
		ctx, cancel := context.WithTimeout(u.ctx, u.bounds().Service.Filled().Start.D()+time.Minute)
		defer cancel()
		pr, err := svc.AddProject(ctx, p)
		t.added <- added{path: pr.Path, err: err}
		u.invalidate()
	}()
}

// pickRepo adds the repository r to t's projects, or opens the project it
// is already.
func (u *UI) pickRepo(t *site, r protocol.Repository) {
	if r.Added {
		if p := u.projectAt(r.Path); p != nil {
			u.closeAdding()
			u.select_(p)
			return
		}
	}
	u.addBy(t, protocol.AddParams{URL: r.URL})
}

// addPanel is what the + beside the service t opens: the menu, or the field
// one of its ways is typed in.
func (u *UI) addPanel(t *site) W {
	if u.addMode != addMenu {
		return u.pathField(t)
	}
	return inset(4, pad, func(gtx C) D {
		var rows []W
		if t.remote() {
			rows = append(rows, u.repoRows(gtx, t)...)
		}
		item := func(name, label string, do func()) W {
			return func(gtx C) D {
				btn := u.clicks.of("site/add/" + t.Name + "/" + name)
				if u.clicked(gtx, btn) {
					do()
				}
				return u.pressable(gtx, btn, false, 6, stretch(inset(5, 8, u.text(sizeSmall, u.p.Text, label))))
			}
		}
		typed := func(m addMode) func() {
			return func() { u.addMode, u.focusPath, t.addFail = m, true, "" }
		}
		if t.remote() {
			rows = append(rows, item("url", "By URL…", typed(addURL)), item("new", "New project…", typed(addNew)))
		} else {
			rows = append(rows, item("pick", "Choose a folder…", func() { u.pickLocal() }), item("url", "Clone by URL…", typed(addURL)))
		}
		if t.addFail != "" {
			rows = append(rows, inset(4, 2, u.text(sizeSmall, u.p.Fail, t.addFail)))
		}
		return column(2, rows...)(gtx)
	})
}

// repoRows are a server's repositories, found by what is typed above them.
func (u *UI) repoRows(gtx C, t *site) []W {
	if u.addMode == addMenu && u.focusPath {
		u.focusPath = false
		gtx.Execute(key.FocusCmd{Tag: &u.repoQuery})
	}
	search := box(u.p.Bg, u.p.Accent, 6, 8, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		ed := material.Editor(u.th, &u.repoQuery, "find a repository")
		ed.TextSize = sizeSmall
		return ed.Layout(gtx)
	})
	rows := []W{search}
	switch r := t.repoList; {
	case t.asking:
		rows = append(rows, inset(4, 8, u.text(sizeSmall, u.p.Faint, "asking GitHub…")))
	case r != nil && r.err != "":
		rows = append(rows, inset(4, 8, u.text(sizeSmall, u.p.Fail, r.err)))
	case r != nil:
		found := reposMatching(r.list, u.repoQuery.Text())
		if len(found) == 0 {
			rows = append(rows, inset(4, 8, u.text(sizeSmall, u.p.Faint, "no repository by that name")))
		}
		for _, repo := range found {
			rows = append(rows, u.repoRow(t, repo))
		}
	}
	return append(rows, layout.Spacer{Height: 4}.Layout)
}

// repoRow is one repository: its name, and whether it is private, added
// already, or being cloned.
func (u *UI) repoRow(t *site, r protocol.Repository) W {
	return func(gtx C) D {
		btn := u.clicks.of("site/repo/" + t.Name + "/" + r.Name)
		if u.clicked(gtx, btn) && t.cloning == "" {
			u.pickRepo(t, r)
		}
		mark := ""
		switch {
		case t.cloning == r.URL:
			mark = "cloning…"
		case r.Added:
			mark = "added"
		case r.Private:
			mark = "private"
		}
		return u.pressable(gtx, btn, false, 6, stretch(inset(5, 8, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(8)}.Layout(gtx,
				layout.Flexed(1, u.oneLine(sizeSmall, u.p.Text, r.Name)),
				layout.Rigid(u.text(sizeSmall, u.p.Faint, mark)),
			)
		})))
	}
}

// pickLocal asks the system for a folder of this machine's to add; where it
// cannot, the field a folder is typed in opens instead.
func (u *UI) pickLocal() {
	go func() {
		path, err := pickFolder(u.ctx, "Choose the folder of a project")
		if err != nil || path != "" {
			u.chosen <- chosen{path: path, unavailable: err != nil}
			u.invalidate()
		}
	}()
}

// submitted is the field's line, entered: added to the service it is open
// for, as what the field was opened for.
func (u *UI) submitted(text string) {
	t := u.addingTo
	text = strings.TrimSpace(text)
	if t == nil || text == "" {
		return
	}
	switch {
	case u.addMode == addURL:
		u.addBy(t, protocol.AddParams{URL: text})
	case u.addMode == addNew:
		u.addBy(t, protocol.AddParams{New: text})
	default:
		u.addProject(text)
	}
}

// submits drains the field's events: Enter adds what it holds.
func (u *UI) submits(gtx C, ed *widget.Editor) {
	for {
		e, ok := ed.Update(gtx)
		if !ok {
			return
		}
		if s, ok := e.(widget.SubmitEvent); ok && u.addingTo != nil {
			u.acted = true
			u.submitted(s.Text)
		}
	}
}
