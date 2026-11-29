package ui

import (
	"fmt"

	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"github.com/igannytskyi/iflow/internal/flow"
	"github.com/igannytskyi/iflow/internal/workspace"
)

// A task is shown in three windows: across the top its progress, the six
// phases as one line of steps, each with how it stands, what it took and
// cost; under it the phase chosen, as a window of its own — the
// specification, the plan, the execution with each unit's agent beside
// what it changed, the verdicts, what landed — and beside that what the
// task has cost. The phase's window follows the phase the task is in, or
// the one waiting on the person, until the person clicks another step.

// costsView is the window of what the task has cost: the money and the
// time, by agent and by what each was handed; and, where one is open, the
// handover or the object read beside the phase.
func (u *UI) costsView(p *project, s shown) W {
	return func(gtx C) D {
		rows := append([]W{u.strong(sizeSmall, u.p.Text, "Costs")}, u.statsRows(p, s, true)...)
		l := u.lists.of("costs/" + p.path)
		return material.List(u.th, l).Layout(gtx, len(rows), func(gtx C, i int) D {
			top := unit.Dp(6)
			if i == 0 {
				top = 12
			}
			return layout.Inset{Top: top, Bottom: 2, Left: 14, Right: 14}.Layout(gtx, rows[i])
		})
	}
}

// phaseOf is the phase shown in its window: the one the task waits on the
// person in, or else the one chosen — which follows the task while the
// person has not chosen another.
func (u *UI) phaseOf(p *project, s shown) int {
	if s.live && s.v.Question != "" {
		n := 1 // the question is the specification's, unless a phase after it asks
		for a := 2; a <= 6; a++ {
			if s.status[a] == flow.Waiting {
				n = a
			}
		}
		return n
	}
	return max(1, min(p.area, 6))
}

// phaseView is the window of the phase chosen: over it what the person is
// asked, if anything; in it, apart, what the phase produced — its
// artifacts, each opened to read in a tab of its own — and the work its
// agents did.
func (u *UI) phaseView(p *project, s shown) W {
	return func(gtx C) D {
		n := u.phaseOf(p, s)
		// A specification waiting for the person is opened for them to read.
		if n == 1 && s.live && s.v.Question != "" && p.openedFor != s.v.Question {
			p.openedFor = s.v.Question
			if it := itemOf(s.c, "Specification"); it != nil {
				p.item, p.handedView = it, ""
			}
		}
		head := []W{inset(10, gutter, row(10,
			u.mono(sizeSmall, u.p.Accent, fmt.Sprintf("%02d", n)),
			u.strong(sizeTitle, u.p.Text, u.model.Area(n).Name),
			u.statusChip(s.status[n]),
			u.text(sizeSmall, u.p.Muted, costLine(inArea(s.costs, n)))))}
		// What the person is asked, or can do, stands over the phase.
		var asked []W
		switch {
		case n == 1:
			asked = u.specState(p, s)
		case n == 5 && s.live && s.v.Question != "":
			asked = []W{u.waitingBar(p, s)}
		}
		for _, w := range asked {
			head = append(head, inset(4, gutter, w))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(column(0, head...)),
			layout.Rigid(u.hairline),
			layout.Flexed(1, func(gtx C) D {
				return u.splitOf("phase/artifacts", 280, 200, 520).layout(gtx, u,
					u.artifacts(p, s, n), u.viewer(p, s, n), false)
			}))
	}
}

// itemOf is the change's first item of kind, or nil.
func itemOf(c *workspace.Change, kind string) *workspace.Item {
	if c == nil {
		return nil
	}
	for _, it := range c.Items {
		if it.Kind == kind {
			return it
		}
	}
	return nil
}
