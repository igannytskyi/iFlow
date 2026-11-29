package ui

import (
	"fmt"

	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"github.com/igannytskyi/iflow/internal/flow"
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

// phaseView is the window of the phase chosen.
func (u *UI) phaseView(p *project, s shown) W {
	return func(gtx C) D {
		n := u.phaseOf(p, s)
		head := inset(10, gutter, row(10,
			u.mono(sizeSmall, u.p.Accent, fmt.Sprintf("%02d", n)),
			u.strong(sizeTitle, u.p.Text, u.model.Area(n).Name),
			u.statusChip(s.status[n]),
			u.text(sizeSmall, u.p.Muted, costLine(inArea(s.costs, n)))))
		if n == 4 {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(head),
				layout.Flexed(1, u.execution(p, s)))
		}
		rows := u.phaseRows(p, s, n)
		l := u.lists.of("phase/" + p.path)
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(head),
			layout.Flexed(1, func(gtx C) D {
				return material.List(u.th, l).Layout(gtx, len(rows), func(gtx C, i int) D {
					return layout.Inset{Top: 8, Bottom: 2, Left: gutter, Right: gutter}.Layout(gtx, rows[i])
				})
			}))
	}
}
