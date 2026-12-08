package ui

import (
	"gioui.org/layout"
	"github.com/igannytskyi/iflow/internal/screen/workspace"
)

// entry is one task as a list names it: the project it is in, the key it
// is selected by, what it is for, how it stands, and its change, nil for a
// run that has written none yet.
type entry struct {
	p     *project
	key   string
	title string
	state string
	c     *workspace.Change
}

// entriesOf is every task of p, the run it carries first and then each
// change, newest first; the run's change is the run's and not listed twice.
// It is called while p's workspace is held.
func (u *UI) entriesOf(p *project) []entry {
	var out []entry
	runDir := ""
	if p.run != nil {
		v := p.run.View()
		runDir = v.Dir
		out = append(out, entry{p: p, key: runKey, title: v.Statement, state: p.state(), c: p.live})
	}
	for _, c := range p.order {
		if c.Change.Dir == runDir {
			continue
		}
		s := shown{c: c, running: p.at(c.Change.Dir)}
		for n := 1; n <= 6; n++ {
			s.status[n] = statusOf(c, n)
		}
		out = append(out, entry{p: p, key: c.Change.Dir, title: taskTitle(c), state: s.state(p), c: c})
	}
	return out
}

// everyTask is every task of every project, each project's workspace held
// while it is read: the frame holds the current one's already.
func (u *UI) everyTask() []entry {
	var out []entry
	for _, p := range u.projects {
		if p != u.cur && p.ws != nil {
			p.ws.RLock()
		}
		out = append(out, u.entriesOf(p)...)
		if p != u.cur && p.ws != nil {
			p.ws.RUnlock()
		}
	}
	return out
}

// priorities are the groups the Activity lists tasks in, what most needs
// the person first: what waits for them, what stopped, what landed, what is
// still at work, and what was closed.
var priorities = []struct{ state, name string }{
	{"waiting for you", "Waiting for you"},
	{stateUnreadable, "Unreadable"},
	{"stopped", "Stopped"},
	{"landed", "Landed"},
	{"working", "Working"},
	{"closed", "Closed"},
}

// activityRows is the Activity: every task of every project, grouped by
// how much it needs the person, each opened with a click.
func (u *UI) activityRows() []W {
	all := u.everyTask()
	var rows []W
	for _, g := range priorities {
		var in []entry
		for _, e := range all {
			if e.state == g.state {
				in = append(in, e)
			}
		}
		if len(in) == 0 {
			continue
		}
		if len(rows) > 0 {
			rows = append(rows, layout.Spacer{Height: 6}.Layout)
		}
		col := u.p.Fail
		if g.state != stateUnreadable {
			col = u.stateColor(g.state)
		}
		rows = append(rows, inset(4, 8, u.text(sizeSmall, col, g.name+" · "+itoa(len(in)))))
		for _, e := range in {
			rows = append(rows, u.activityRow(e))
		}
	}
	if len(rows) == 0 {
		rows = append(rows, inset(4, 8, u.text(sizeSmall, u.p.Faint, "No task in any project yet.")))
	}
	return rows
}

// activityRow is one task in the Activity: what it is for, and the
// project it is in.
func (u *UI) activityRow(e entry) W {
	return func(gtx C) D {
		btn := u.clicks.of("activity/" + e.p.path + "/" + e.key)
		if u.clicked(gtx, btn) {
			u.showIn(e.p, e.key, e.c)
		}
		on := u.cur == e.p && e.p.selected == e.key && !u.preferring
		// A change that will not read has a state the palette may not know:
		// its dot is drawn in the failure colour.
		col := u.p.Fail
		if e.c == nil || e.c.Unreadable == "" {
			col = u.stateColor(e.state)
		}
		return u.pressable(gtx, btn, on, 5, stretch(inset(4, 8, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(8)}.Layout(gtx,
				layout.Rigid(dot(col, 7)),
				layout.Flexed(1, u.oneLine(sizeBody, u.p.Text, e.title)),
				layout.Rigid(u.oneLine(sizeSmall, u.p.Faint, e.p.name)),
			)
		})))
	}
}
