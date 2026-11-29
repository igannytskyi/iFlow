package ui

import (
	"fmt"
	"path/filepath"
	"slices"

	"gioui.org/layout"
	"gioui.org/widget/material"

	"github.com/igannytskyi/iflow/internal/artifact"
	"github.com/igannytskyi/iflow/internal/workspace"
)

// A phase's window keeps apart what the phase produced and what its agents
// did, as an editor of agents keeps the files apart from the agents'
// terminals. On the left, the artifacts — the intent, the specification,
// the criteria, the plan, the units, the candidates, the verdicts — by
// kind; a click opens one to read, in a tab of its own on the right. The
// first tab is always the work: what the phase's agents did, step by step,
// each call with what it cost and what it was handed, and the reviews.

// artifacts is the list of what the phase produced, by kind.
func (u *UI) artifacts(p *project, s shown, n int) W {
	return func(gtx C) D {
		var rows []W
		if s.c != nil {
			kind := ""
			for _, it := range s.c.InArea(n) {
				if it.Kind != kind {
					kind = it.Kind
					rows = append(rows, inset(8, 0, u.text(sizeSmall, u.p.Faint, kindName(kind))))
				}
				rows = append(rows, u.artifactRow(p, it))
			}
		}
		if len(rows) == 0 {
			rows = append(rows, inset(8, 0, u.text(sizeSmall, u.p.Faint, "Nothing produced here yet.")))
		}
		l := u.lists.of("phase/artifacts/" + p.path)
		return material.List(u.th, l).Layout(gtx, len(rows), func(gtx C, i int) D {
			return layout.Inset{Left: 12, Right: 8}.Layout(gtx, rows[i])
		})
	}
}

// kindName is an artifact's kind as a heading: its words apart.
func kindName(kind string) string {
	var out []rune
	for i, r := range kind {
		if i > 0 && r >= 'A' && r <= 'Z' {
			out = append(out, ' ')
		}
		out = append(out, r)
	}
	return string(out)
}

// artifactRow is one artifact: its id and what says most about it; a click
// opens it to read.
func (u *UI) artifactRow(p *project, it *workspace.Item) W {
	return func(gtx C) D {
		btn := u.clicks.of("item/" + p.path + "/" + it.Kind + "/" + it.ID)
		if u.clicked(gtx, btn) {
			p.item, p.handedView = it, ""
		}
		return u.pressable(gtx, btn, p.item == it, 6, stretch(inset(4, 6, column(1,
			u.monoLine(sizeSmall, u.p.Text, it.ID),
			u.oneLine(sizeSmall, u.p.Muted, summary(it))))))
	}
}

// viewer is the right of the phase's window: a strip of tabs — the work,
// then each artifact open — over the one chosen.
func (u *UI) viewer(p *project, s shown, n int) W {
	return func(gtx C) D {
		if p.item != nil && !slices.Contains(p.views, p.item) {
			p.views = append(p.views, p.item)
		}
		tab := func(name, label string, on bool, closer func()) W {
			btn := u.clicks.of("phase/tab/" + p.path + "/" + name)
			cls := u.clicks.of("phase/tab/close/" + p.path + "/" + name)
			return func(gtx C) D {
				if u.clicked(gtx, btn) {
					if closer == nil {
						p.item, p.handedView = nil, ""
					} else {
						p.item = viewNamed(p.views, name)
						p.handedView = ""
					}
				}
				if closer != nil && u.clicked(gtx, cls) {
					closer()
				}
				fg := u.p.Muted
				if on {
					fg = u.p.Text
				}
				parts := []W{u.text(sizeSmall, fg, label)}
				if closer != nil {
					parts = append(parts, func(gtx C) D {
						return u.pressable(gtx, cls, false, 4, inset(1, 1, u.icon("close", 10, u.p.Faint)))
					})
				}
				return u.pressable(gtx, btn, on, 6, inset(4, 8, row(6, parts...)))
			}
		}
		tabs := []W{tab("work", "Work", p.item == nil && p.handedView == "", nil)}
		for _, it := range p.views {
			it := it
			tabs = append(tabs, tab(it.Kind+"/"+it.ID, it.ID, p.item == it && p.handedView == "", func() {
				i := slices.Index(p.views, it)
				p.views = slices.Delete(p.views, i, i+1)
				if p.item == it {
					p.item = nil
					if len(p.views) > 0 {
						p.item = p.views[max(0, i-1)]
					}
				}
			}))
		}
		if p.handedView != "" {
			tabs = append(tabs, tab("handed", "handed: "+filepath.Base(p.handedView), true, func() { p.handedView = "" }))
		}
		var body W
		switch {
		case p.handedView != "" && s.c != nil:
			body = u.rows("phase/handed/"+p.path, u.handedPanel(p, s))
		case p.item != nil:
			body = u.rows("phase/item/"+p.path, u.artifactView(p, s, p.item))
		case n == 4:
			body = u.execution(p, s)
		default:
			body = u.rows("phase/work/"+p.path+fmt.Sprint(n), u.work(p, s, n))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(inset(6, 10, u.wrap(4, tabs))),
			layout.Flexed(1, body))
	}
}

// viewNamed is the open artifact a tab is named for.
func viewNamed(views []*workspace.Item, name string) *workspace.Item {
	for _, it := range views {
		if it.Kind+"/"+it.ID == name {
			return it
		}
	}
	return nil
}

// rows lays rows in a list of their own.
func (u *UI) rows(name string, rows []W) W {
	return func(gtx C) D {
		l := u.lists.of(name)
		return material.List(u.th, l).Layout(gtx, len(rows), func(gtx C, i int) D {
			return layout.Inset{Top: 6, Bottom: 2, Left: gutter, Right: gutter}.Layout(gtx, rows[i])
		})
	}
}

// work is what the phase's agents did: the run's steps in it, each model
// call with what it cost and what it was handed, and the reviews.
func (u *UI) work(p *project, s shown, n int) []W {
	var out []W
	if s.live {
		for _, st := range s.v.Steps {
			if st.Area != n {
				continue
			}
			c := u.p.Muted
			if st.Bad {
				c = u.p.Fail
			}
			out = append(out, func(gtx C) D {
				return layout.Flex{Gap: gtx.Dp(10)}.Layout(gtx,
					layout.Rigid(u.mono(sizeSmall, u.p.Faint, st.At.Format("15:04:05"))),
					layout.Flexed(1, u.text(sizeSmall, c, st.Text)))
			})
		}
	}
	if calls := inArea(s.costs, n); len(calls) > 0 {
		out = append(out, u.text(sizeSmall, u.p.Faint, "THE AGENTS' CALLS — open one to read what it was handed"))
		for i, c := range calls {
			out = append(out, u.callRow(p, i, c))
		}
	}
	if s.c != nil {
		switch n {
		case 1:
			out = append(out, u.reviews(s.c.Change.Dir, "specification")...)
		case 2:
			out = append(out, u.reviews(s.c.Change.Dir, "plan")...)
		}
	}
	if len(out) == 0 {
		out = append(out, u.text(sizeSmall, u.p.Faint, "No agent has worked in this phase yet."))
	}
	return out
}

// callRow is one model call: who, what it cost, and, where it was kept,
// a way to read what it was handed.
func (u *UI) callRow(p *project, i int, c artifact.Cost) W {
	return func(gtx C) D {
		btn := u.clicks.of(fmt.Sprintf("phase/call/%s/%d/%s", p.path, i, c.Kept))
		if c.Kept != "" && u.clicked(gtx, btn) {
			p.handedView, p.item = c.Kept, nil
		}
		line := row(10,
			u.strong(sizeSmall, u.p.Text, roleOf(c)),
			u.oneLine(sizeSmall, u.p.Muted, c.What),
			u.oneLine(sizeSmall, u.p.Faint, costLine([]artifact.Cost{c})))
		if c.Kept == "" {
			return inset(3, 4, line)(gtx)
		}
		return u.pressable(gtx, btn, p.handedView == c.Kept, 6, inset(3, 4, line))
	}
}

// artifactView is an artifact open to read: the specification and a unit
// as their documents, a candidate as what it changed, any other by every
// cell the gate read.
func (u *UI) artifactView(p *project, s shown, it *workspace.Item) []W {
	c := changeOf(p, s)
	switch it.Kind {
	case "Specification":
		return u.specDoc(p, s)
	case "WorkUnit":
		if c != nil {
			if doc := u.prose(filepath.Join(c.Change.Dir, artifact.UnitsDir, it.ID+".md"), ""); len(doc) > 0 {
				return doc
			}
		}
	case "Candidate":
		return append([]W{u.text(sizeSmall, u.p.Faint, "WHAT "+it.Field("Unit")+" CHANGED")}, u.diffOf(c, it.Field("Unit"))...)
	}
	if c == nil {
		return []W{u.text(sizeSmall, u.p.Faint, "not written yet")}
	}
	return u.itemDetail(p, c, it)
}
