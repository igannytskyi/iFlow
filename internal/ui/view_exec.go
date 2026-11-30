package ui

import (
	"fmt"
	"slices"
	"strings"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget/material"

	"github.com/igannytskyi/iflow/internal/harness"
	"github.com/igannytskyi/iflow/internal/protocol"
	"github.com/igannytskyi/iflow/internal/service"
	"github.com/igannytskyi/iflow/internal/workspace"
)

// The execution's window: the units carried, one chosen, and for it what
// its agent did beside what it changed — the transcript and the diff side
// by side, as a terminal of panes shows an agent beside its changes.

// execution is the window of the execution phase.
func (u *UI) execution(p *project, s shown) W {
	return func(gtx C) D {
		units := unitsOf(u, s)
		if len(units) == 0 {
			return inset(pad, gutter, u.text(sizeSmall, u.p.Faint, "No unit has been carried yet: what each agent does and changes is shown here as it goes."))(gtx)
		}
		unit := p.unit
		if !slices.Contains(units, unit) {
			unit = unitAtWork(u, s, units)
		}
		var chips []W
		for _, un := range units {
			btn := u.clicks.of("exec/" + p.path + "/unit/" + un)
			if u.clicked(gtx, btn) {
				p.unit, unit = un, un
			}
			chips = append(chips, func(gtx C) D {
				fg := u.p.Muted
				if un == unit {
					fg = u.p.Accent
				}
				return u.pressable(gtx, btn, un == unit, 4, inset(2, 6, u.mono(sizeSmall, fg, un)))
			})
		}
		agent := s.v.Agent
		if len(agent) == 0 && s.c != nil {
			agent = u.tracesOf(s.c)
		}
		list := func(name string, rows []W) W {
			return func(gtx C) D {
				l := u.lists.of("exec/" + p.path + "/" + name)
				return material.List(u.th, l).Layout(gtx, len(rows), func(gtx C, i int) D {
					return layout.Inset{Top: 6, Bottom: 2, Left: gutter, Right: gutter}.Layout(gtx, rows[i])
				})
			}
		}
		transcript := list("agent", []W{
			u.text(sizeSmall, u.p.Faint, "What its agent did"),
			u.agentFeed(p, unit, agent[unit], forUnit(inArea(s.costs, 4), unit)),
		})
		changed := list("diff", append([]W{u.text(sizeSmall, u.p.Faint, "What it changed")}, u.diffOf(changeOf(p, s), unit)...))
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(inset(4, gutter, u.wrap(4, chips))),
			layout.Flexed(1, func(gtx C) D {
				return u.splitOf("exec/agent", 460, 260, 900).layout(gtx, u, transcript, changed, false)
			}),
		)
	}
}

// unitsOf is the units the task has carried or is carrying, in order.
func unitsOf(u *UI, s shown) []string {
	set := map[string]bool{}
	for un := range s.v.Agent {
		set[un] = true
	}
	if s.c != nil {
		for un := range u.tracesOf(s.c) {
			set[un] = true
		}
		for _, it := range s.c.Items {
			if it.Kind == "Candidate" && it.Field("Unit") != "" {
				set[it.Field("Unit")] = true
			}
		}
	}
	return sortedStrings(set)
}

// unitAtWork is the unit an agent is at work on, or the last one.
func unitAtWork(u *UI, s shown, units []string) string {
	for _, un := range units {
		events := s.v.Agent[un]
		if len(events) > 0 && events[len(events)-1].Kind != harness.Ended {
			return un
		}
	}
	return units[len(units)-1]
}

// changeOf is the change the task has on view, as its folder stands.
func changeOf(p *project, s shown) *workspace.Change {
	if s.c != nil {
		return s.c
	}
	return p.live
}

// diffOf is what the unit's candidate changed, file by file: the unified
// diff, lines added on green, removed on red, each hunk's place in accent.
func (u *UI) diffOf(c *workspace.Change, unit string) []W {
	if c == nil {
		return []W{u.text(sizeSmall, u.p.Faint, "Nothing is written yet.")}
	}
	cand := ""
	for _, it := range c.Items {
		if it.Kind == "Candidate" && it.Field("Unit") == unit {
			cand = it.ID
		}
	}
	if cand == "" {
		return []W{u.text(sizeSmall, u.p.Faint, unit+" has no candidate yet: what it changed is shown once it has one.")}
	}
	files := memo(u.docs, "diff|"+c.Change.Dir+"|"+cand, func() []protocol.FileDiff {
		d, _ := service.CandidateDiff(c.Change.Dir, cand)
		return d
	})
	if len(files) == 0 {
		return []W{u.text(sizeSmall, u.p.Faint, cand+" changed no file.")}
	}
	var out []W
	for _, f := range files {
		head := []W{u.mono(sizeSmall, u.p.Text, f.Path)}
		switch {
		case f.Unrecorded:
			head = append(head, u.text(sizeSmall, u.p.Faint, "how it stood before is not known"))
		default:
			if f.New {
				head = append(head, u.chip(u.p.OKSoft, u.p.OK, "new"))
			}
			head = append(head, u.mono(sizeSmall, u.p.OK, fmt.Sprintf("+%d", f.Added)), u.mono(sizeSmall, u.p.Fail, fmt.Sprintf("−%d", f.Removed)))
		}
		out = append(out, row(8, head...))
		var lines []W
		for _, l := range strings.Split(strings.TrimRight(f.Unified, "\n"), "\n") {
			if l == "" || strings.HasPrefix(l, "---") || strings.HasPrefix(l, "+++") {
				continue
			}
			lines = append(lines, u.diffLine(l))
		}
		if len(lines) > 0 {
			out = append(out, column(0, lines...))
		}
	}
	return out
}

// diffLine is one line of a unified diff, coloured by what it is, in the
// fixed-width face.
func (u *UI) diffLine(l string) W {
	bg, fg := u.diffColors(l)
	return func(gtx C) D {
		macro := op.Record(gtx.Ops)
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		dims := layout.Inset{Left: 6, Right: 6}.Layout(gtx, u.monoLine(sizeSmall, fg, strings.ReplaceAll(l, "\t", "    ")))
		call := macro.Stop()
		if bg.A > 0 {
			paint.FillShape(gtx.Ops, bg, clip.Rect{Max: dims.Size}.Op())
		}
		call.Add(gtx.Ops)
		return dims
	}
}

// diffColors is how a line of a unified diff is coloured: a hunk's place in
// accent, a line added on green, one removed on red, the rest plain.
func (u *UI) diffColors(l string) (bg, fg colorNRGBA) {
	// In colour alone, as a terminal draws a diff: no ground under a line.
	switch {
	case strings.HasPrefix(l, "@@"):
		return colorNRGBA{}, u.p.Accent
	case strings.HasPrefix(l, "+"):
		return colorNRGBA{}, u.p.OK
	case strings.HasPrefix(l, "-"):
		return colorNRGBA{}, u.p.Fail
	}
	return colorNRGBA{}, u.p.Text
}
