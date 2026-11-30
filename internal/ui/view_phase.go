package ui

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"

	"gioui.org/layout"
	"gioui.org/widget/material"

	"github.com/igannytskyi/iflow/internal/artifact"
	"github.com/igannytskyi/iflow/internal/workspace"
)

// What a phase produced and what its agents did are windows apart, as an
// editor of agents keeps the files apart from the agents' terminals: the
// phase's window lists the artifacts — the intent, the specification, the
// criteria, the plan, the units, the candidates, the verdicts — by kind,
// and a click opens one in a window of its own; the work's window is what
// the phase's agents did, step by step, each call with what it cost and,
// opened, what it was handed, and the reviews.

// artifacts is the list of what the phase produced, by kind.
func (u *UI) artifacts(p *project, s shown, n int, ws *windows) W {
	return func(gtx C) D {
		var rows []W
		if n == 1 {
			// How the specification stands, and what the person can do with
			// it, heads what the first phase produced.
			for _, w := range u.specState(p, s) {
				rows = append(rows, inset(6, 0, w))
			}
		}
		if s.c != nil {
			kind := ""
			for _, it := range s.c.InArea(n) {
				if it.Kind != kind {
					kind = it.Kind
					rows = append(rows, inset(10, 6, u.text(sizeSmall, u.p.Faint, kindName(kind))))
				}
				rows = append(rows, u.artifactRow(p, it, ws))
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

// kindName is an artifact's kind as a heading: its words apart, in
// sentence case.
func kindName(kind string) string {
	var out []rune
	for i, r := range kind {
		if i > 0 && r >= 'A' && r <= 'Z' {
			out = append(out, ' ', r-'A'+'a') // sentence case: the first word's capital only
			continue
		}
		out = append(out, r)
	}
	return string(out)
}

// artifactRow is one artifact: its id and what says most about it; a click
// opens it to read in the artifact's window.
func (u *UI) artifactRow(p *project, it *workspace.Item, ws *windows) W {
	return func(gtx C) D {
		btn := u.clicks.of("item/" + p.path + "/" + it.Kind + "/" + it.ID)
		if u.clicked(gtx, btn) {
			ws.do(func() { ws.openArtifact(it) })
		}
		open := slices.ContainsFunc(ws.root.leaves(), func(w *window) bool { return w.item == it })
		return u.pressable(gtx, btn, open, 6, stretch(inset(5, 6, func(gtx C) D {
			// A name that is its own summary — a file, a condition — is said
			// once.
			if sum := summary(it); !isID(it.ID) && (sum == "" || sum == it.ID) {
				return u.oneLine(sizeBody, u.p.Text, it.ID)(gtx)
			}
			return layout.Flex{Alignment: layout.Baseline, Gap: gtx.Dp(8)}.Layout(gtx,
				layout.Rigid(u.idLine(it.ID)),
				layout.Flexed(1, u.oneLine(sizeBody, u.p.Text, summary(it))))
		})))
	}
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
					layout.Rigid(u.text(sizeSmall, u.p.Faint, st.At.Format("15:04:05"))),
					layout.Flexed(1, u.text(sizeSmall, c, st.Text)))
			})
		}
	}
	if calls := inArea(s.costs, n); len(calls) > 0 {
		out = append(out, u.text(sizeSmall, u.p.Faint, "The agents' calls — open one to read what it was handed"))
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
			p.handedView = c.Kept // opened in the artifact's window, next frame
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
		return append([]W{u.text(sizeSmall, u.p.Faint, "What "+it.Field("Unit")+" changed")}, u.diffOf(c, it.Field("Unit"))...)
	}
	if c == nil {
		return []W{u.text(sizeSmall, u.p.Faint, "not written yet")}
	}
	return u.itemDetail(p, c, it)
}

// isID says whether a name is an object's identifier — letters, a dash and
// a number, as CR-001-01 — and not words, a file or a path.
var isID = regexp.MustCompile(`^[A-Z]{2,}-\d`).MatchString

// idLine is an artifact's name in its row: an identifier in the fixed face,
// anything else in the window's own.
func (u *UI) idLine(id string) W {
	if isID(id) {
		return u.monoLine(sizeSmall, u.p.Muted, id)
	}
	return u.oneLine(sizeBody, u.p.Text, id)
}
