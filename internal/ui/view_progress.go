package ui

import (
	"fmt"
	"image"
	"strings"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"github.com/igannytskyi/iflow/internal/artifact"
	"github.com/igannytskyi/iflow/internal/flow"
)

// A task is shown in two windows side by side: on the left how it stands —
// its six phases one under another, each with how it stands, what it took
// and cost, and for the one at work what it is doing now; under them what
// the task has cost. On the right the phase chosen, as a window of its
// own: the specification, the plan, the execution with each unit's agent
// beside what it changed, the verdicts, what landed. The window on the
// right follows the phase the task is in, until the person chooses
// another.

// progress is the window of how the task stands.
func (u *UI) progress(p *project, s shown) W {
	return func(gtx C) D {
		rows := []W{
			u.clipped2(sizeBody, u.p.Text, s.title()),
			row(6, dot(u.stateColor(s.state(p)), 7), u.text(sizeSmall, u.stateColor(s.state(p)), s.state(p))),
		}
		for n := 1; n <= 6; n++ {
			rows = append(rows, u.phaseRow(p, s, n))
		}
		rows = append(rows, u.hairline)
		rows = append(rows, u.statsRows(p, s, true)...)
		l := u.lists.of("progress/" + p.path)
		return material.List(u.th, l).Layout(gtx, len(rows), func(gtx C, i int) D {
			top := unit.Dp(6)
			if i == 0 {
				top = 14
			}
			return layout.Inset{Top: unit.Dp(top), Bottom: 2, Left: 14, Right: 14}.Layout(gtx, rows[i])
		})
	}
}

// clipped2 is text cut to two lines, in the heavier weight.
func (u *UI) clipped2(size unit.Sp, c colorNRGBA, s string) W {
	return func(gtx C) D {
		l := material.Label(u.th, size, s)
		l.Color, l.MaxLines, l.Font.Weight = c, 2, font.SemiBold
		return l.Layout(gtx)
	}
}

// phaseRow is one phase in the progress: its mark, its name, what it took
// and cost, and, at work, what it is doing now; chosen, it is the one
// shown on the right.
func (u *UI) phaseRow(p *project, s shown, n int) W {
	return func(gtx C) D {
		btn := u.clicks.of(fmt.Sprintf("graph/%s/%d", p.path, n))
		if u.clicked(gtx, btn) {
			p.area = n
		}
		status := s.status[n]
		chosen := u.phaseOf(p, s) == n
		mine := inArea(s.costs, n)
		spent := 0.0
		for _, c := range mine {
			spent += c.CostUSD
		}
		var meta []string
		if s.live {
			if first, last := areaTimes(s.v, n); !first.IsZero() {
				meta = append(meta, elapsed(last.Sub(first).Milliseconds()))
			}
		} else if ms := artifact.Total(mine).ElapsedMS; ms > 0 {
			meta = append(meta, elapsed(ms))
		}
		if spent > 0 {
			meta = append(meta, money(spent))
		}
		now := ""
		if s.live && status == flow.Working {
			for _, st := range s.v.Steps {
				if st.Area == n {
					now = st.Text
				}
			}
			if n == 4 {
				if at := atWork(s.v.Agent); len(at) > 0 {
					now = strings.Join(at, "\n")
				}
			}
		}
		name := u.model.Area(n).Name
		fg := u.p.Muted
		if chosen {
			fg = u.p.Text
		}
		mark := func(gtx C) D {
			size := gtx.Dp(14)
			u.stepMark(gtx, status, size)
			return D{Size: image.Pt(size, size)}
		}
		lines := []W{func(gtx C) D {
			return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
				layout.Flexed(1, u.stepName(chosen, fg, fmt.Sprintf("%02d  %s", n, name))),
				layout.Rigid(u.oneLine(sizeSmall, u.stateText(status), statusWord(status))))
		}}
		if len(meta) > 0 {
			lines = append(lines, u.oneLine(sizeSmall, u.p.Faint, strings.Join(meta, " · ")))
		}
		if now != "" {
			lines = append(lines, u.clipLines(sizeSmall, u.p.Accent, now, 3))
		}
		return u.pressable(gtx, btn, chosen, 8, inset(6, 8, func(gtx C) D {
			return layout.Flex{Gap: gtx.Dp(10)}.Layout(gtx,
				layout.Rigid(inset(2, 0, mark)),
				layout.Flexed(1, column(2, lines...)))
		}))
	}
}

// clipLines is text cut to n lines.
func (u *UI) clipLines(size unit.Sp, c colorNRGBA, s string, n int) W {
	return func(gtx C) D {
		l := material.Label(u.th, size, s)
		l.Color, l.MaxLines = c, n
		return l.Layout(gtx)
	}
}

// phaseOf is the phase shown on the right: the one the task waits on the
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
