package ui

import (
	"image"
	"slices"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget/material"
	"github.com/igannytskyi/iflow/internal/screen/workspace"
	"github.com/igannytskyi/iflow/internal/tuning"
)

// The window's tasks are tabs across its top, as a terminal of sessions
// names its sessions: each task opened is a tab naming it, its project and
// how it stands — working, waiting for you, stopped, landed — and a click
// brings it back with its panes as they were. Closing a tab closes nothing
// but the tab.

// tab is one task open in the window: its project, and the key it is
// selected by there.
type tab struct {
	path, key string
}

// taskOf is the task p knows by key: its title, how it stands, and its
// change, if it has one yet; ok is false where p has no such task.
func taskOf(p *project, key string) (title, state string, c *workspace.Change, ok bool) {
	if key == runKey {
		if p.run == nil {
			return "", "", nil, false
		}
		return p.run.View().Statement, p.state(), p.live, true
	}
	if p.run != nil {
		if v := p.run.View(); v.Dir != "" && v.Dir == key {
			return v.Statement, p.state(), p.live, true
		}
	}
	i := slices.IndexFunc(p.order, func(c *workspace.Change) bool { return c.Change.Dir == key })
	if i < 0 {
		return "", "", nil, false
	}
	c = p.order[i]
	s := shown{c: c, running: p.at(c.Change.Dir)}
	for n := 1; n <= 6; n++ {
		s.status[n] = statusOf(c, n)
	}
	return taskTitle(c), s.state(p), c, true
}

// keepTab opens a tab for the task p has on view, if it has none.
func (u *UI) keepTab(p *project) {
	if !inTask(p) {
		return
	}
	t := tab{p.path, p.selected}
	if !slices.Contains(u.tabs, t) {
		u.tabs = append(u.tabs, t)
	}
}

// projectOf is the project at path, or nil.
func (u *UI) projectOf(path string) *project {
	i := slices.IndexFunc(u.projects, func(p *project) bool { return p.path == path })
	if i < 0 {
		return nil
	}
	return u.projects[i]
}

// taskIn is taskOf, read under the lock of p's workspace, which the gate
// writes as it checks: the frame holds the lock of the project on view
// only.
func (u *UI) taskIn(p *project, key string) (title, state string, c *workspace.Change, ok bool) {
	if p != u.cur && p.ws != nil {
		p.ws.RLock()
		defer p.ws.RUnlock()
	}
	return taskOf(p, key)
}

// showIn makes p the project on view, showing its task key: under the
// lock of its workspace where the frame does not hold it.
func (u *UI) showIn(p *project, key string, c *workspace.Change) {
	if p != u.cur && p.ws != nil {
		p.ws.RLock()
		defer p.ws.RUnlock()
	}
	u.openProject(p)
	p.show(key, c)
}

// tabBar is the tabs, the task on view among them marked; nothing while no
// task is open.
func (u *UI) tabBar(gtx C) D {
	// A tab whose task is gone — closed, or a run's that became its
	// change — is taken away.
	u.tabs = slices.DeleteFunc(u.tabs, func(t tab) bool {
		p := u.projectOf(t.path)
		if p == nil {
			return true
		}
		_, _, _, ok := u.taskIn(p, t.key)
		return !ok
	})
	if len(u.tabs) == 0 {
		return D{}
	}
	var items []W
	// Laid from a copy: a tab closed by its click is taken from u.tabs as
	// the bar is laid.
	for _, t := range slices.Clone(u.tabs) {
		p := u.projectOf(t.path)
		title, state, c, _ := u.taskIn(p, t.key)
		on := u.cur == p && p.selected == t.key && !u.preferring
		open, closer := u.clicks.of("tab/"+t.path+"/"+t.key), u.clicks.of("tab/close/"+t.path+"/"+t.key)
		if u.clicked(gtx, open) {
			u.showIn(p, t.key, c)
		}
		if u.clicked(gtx, closer) {
			u.closeTab(t)
		}
		items = append(items, func(gtx C) D {
			// A tab is a pill: the one on view raised on a card, the rest
			// on the ground, each its state, its task and, quieter, where.
			gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(300))
			pill := func(gtx C) D {
				return inset(5, 10, func(gtx C) D {
					return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(7)}.Layout(gtx,
						layout.Rigid(u.stateMark(gtx, state)),
						layout.Flexed(1, func(gtx C) D {
							return layout.Flex{Alignment: layout.Baseline, Gap: gtx.Dp(6)}.Layout(gtx,
								layout.Rigid(u.oneLine(sizeSmall, u.p.Text, title)),
								layout.Flexed(1, u.oneLine(sizeSmall, u.p.Faint, p.name)))
						}),
						layout.Rigid(func(gtx C) D {
							fg := u.p.Faint
							if closer.Hovered() {
								fg = u.p.Text
							}
							return u.pressable(gtx, closer, false, 4, inset(2, 2, u.icon("close", 11, fg)))
						}),
					)
				})(gtx)
			}
			return open.Layout(gtx, func(gtx C) D {
				if on {
					return u.paneCard(true, pill)(gtx)
				}
				macro := op.Record(gtx.Ops)
				d := pill(gtx)
				call := macro.Stop()
				if open.Hovered() {
					paint.FillShape(gtx.Ops, u.p.Line, clip.UniformRRect(image.Rectangle{Max: d.Size}, gtx.Dp(cardRadius)).Op(gtx.Ops))
				}
				call.Add(gtx.Ops)
				return d
			})
		})
	}
	// Many tabs scroll sideways, as a terminal's do.
	l := u.lists.of("tabs")
	l.Axis = layout.Horizontal
	return layout.Inset{Top: paneGap, Left: paneGap, Right: paneGap}.Layout(gtx, func(gtx C) D {
		return material.List(u.th, l).Layout(gtx, len(items), func(gtx C, i int) D {
			return layout.Inset{Right: 4}.Layout(gtx, items[i])
		})
	})
}

// closeTab takes the tab away; were its task on view, the tab before it is
// shown, or the project's overview.
func (u *UI) closeTab(t tab) {
	i := slices.Index(u.tabs, t)
	if i < 0 {
		return
	}
	u.tabs = slices.Delete(u.tabs, i, i+1)
	p := u.projectOf(t.path)
	if p == nil || u.cur != p || p.selected != t.key {
		return
	}
	if len(u.tabs) == 0 {
		p.selected, p.item = "", nil
		return
	}
	next := u.tabs[max(0, i-1)]
	if q := u.projectOf(next.path); q != nil {
		_, _, c, _ := u.taskIn(q, next.key)
		u.showIn(q, next.key, c)
	}
}

// nextTab shows the tab after the one on view, or before it for by -1,
// round the end; it reports whether there was a tab to go to.
func (u *UI) nextTab(by int) bool {
	if len(u.tabs) == 0 {
		return false
	}
	i := -1
	if u.cur != nil {
		i = slices.Index(u.tabs, tab{u.cur.path, u.cur.selected})
	}
	t := u.tabs[((i+by)%len(u.tabs)+len(u.tabs))%len(u.tabs)]
	if p := u.projectOf(t.path); p != nil {
		_, _, c, _ := u.taskIn(p, t.key)
		u.showIn(p, t.key, c)
	}
	return true
}

// stateMark is how a tab says how its task stands, as a terminal's tab
// says how its program does: turning while it works, a mark where it
// waits for the person, a dot otherwise.
func (u *UI) stateMark(gtx C, state string) W {
	switch state {
	case "working":
		gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(tuning.Timings().Frame.D())})
		return u.spinning(gtx, 11, u.stateColor(state))
	case "waiting for you":
		return u.strong(sizeSmall, u.p.Note, "!")
	}
	return dot(u.stateColor(state), 7)
}

// waiting is how many tasks wait for the person, in every project: what
// the Dock's badge says.
func (u *UI) waiting() int {
	n := 0
	for _, p := range u.projects {
		if p.run != nil && !p.run.View().Finished && p.run.View().Question != "" {
			n++
		}
	}
	return n
}
