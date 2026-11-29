package ui

import (
	"cmp"
	"image"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"github.com/igannytskyi/iflow/internal/flow"
	"github.com/igannytskyi/iflow/internal/harness"
)

// stepName is a phase's name: cut to its width, heavier for the phase
// shown.
func (u *UI) stepName(chosen bool, fg colorNRGBA, name string) W {
	if chosen {
		return func(gtx C) D {
			l := material.Label(u.th, sizeSmall, name)
			l.Color, l.MaxLines, l.Font.Weight = fg, 1, font.SemiBold
			return l.Layout(gtx)
		}
	}
	return u.oneLine(sizeSmall, fg, name)
}

// stepMark is how an area stands, as a mark size pixels across: a filled
// tick done, a turning ring at work, a filled ring waiting for the person,
// a cross stopped, an empty ring not yet.
func (u *UI) stepMark(gtx C, status flow.Status, size int) {
	s := float32(size)
	circle := clip.Ellipse{Max: image.Pt(size, size)}
	stroke := func(c colorNRGBA, draw func(p *clip.Path)) {
		var p clip.Path
		p.Begin(gtx.Ops)
		draw(&p)
		paint.FillShape(gtx.Ops, c, clip.Stroke{Path: p.End(), Width: float32(gtx.Dp(1.5))}.Op())
	}
	switch status {
	case flow.Done:
		paint.FillShape(gtx.Ops, u.p.OK, circle.Op(gtx.Ops))
		stroke(u.p.Surface, func(p *clip.Path) {
			p.MoveTo(f32pt(s*0.28, s*0.52))
			p.LineTo(f32pt(s*0.44, s*0.68))
			p.LineTo(f32pt(s*0.72, s*0.36))
		})
	case flow.Failed:
		paint.FillShape(gtx.Ops, u.p.Fail, circle.Op(gtx.Ops))
		stroke(u.p.Surface, func(p *clip.Path) {
			p.MoveTo(f32pt(s*0.33, s*0.33))
			p.LineTo(f32pt(s*0.67, s*0.67))
			p.MoveTo(f32pt(s*0.67, s*0.33))
			p.LineTo(f32pt(s*0.33, s*0.67))
		})
	case flow.Waiting:
		paint.FillShape(gtx.Ops, u.p.Note, circle.Op(gtx.Ops))
		inner := size / 3
		st := op.Offset(image.Pt(size/2-inner/2, size/2-inner/2)).Push(gtx.Ops)
		paint.FillShape(gtx.Ops, u.p.Surface, clip.Ellipse{Max: image.Pt(inner, inner)}.Op(gtx.Ops))
		st.Pop()
	case flow.Working:
		paint.FillShape(gtx.Ops, u.p.Surface, circle.Op(gtx.Ops))
		gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(50 * time.Millisecond)})
		u.spinning(gtx, unit.Dp(float32(size)/gtx.Metric.PxPerDp), u.p.Accent)(gtx)
	default:
		paint.FillShape(gtx.Ops, u.p.Surface, circle.Op(gtx.Ops))
		stroke(u.p.Line, func(p *clip.Path) {
			p.MoveTo(f32pt(s/2+s/2-1, s/2))
			p.ArcTo(f32pt(s/2, s/2), f32pt(s/2, s/2), 6.2831)
		})
	}
}

func (u *UI) stateText(s flow.Status) colorNRGBA {
	switch s {
	case flow.Working:
		return u.p.Accent
	case flow.Waiting:
		return u.p.Note
	case flow.Failed:
		return u.p.Fail
	case flow.Done:
		return u.p.OK
	}
	return u.p.Faint
}

// statusWord is how an area stands, said to a person.
func statusWord(s flow.Status) string {
	switch s {
	case flow.Idle:
		return "not yet"
	case flow.Waiting:
		return "waiting" // for you: the node is too narrow to say so
	}
	return string(s)
}

// atWork is each agent still at work, by its unit, and what it did last —
// a call, a saying, a refusal: a line each, the units in order.
func atWork(agent map[string][]harness.Event) []string {
	var out []string
	for _, unit := range sortedStrings(agent) {
		events := agent[unit]
		if len(events) == 0 || events[len(events)-1].Kind == harness.Ended {
			continue
		}
		// What it did, not what it was answered or what it cost so far.
		i := len(events) - 1
		for i > 0 && (events[i].Kind == harness.Spent || events[i].Kind == harness.Got) {
			i--
		}
		last := events[i]
		what := cmp.Or(last.Tool, string(last.Kind))
		if d := strings.Join(strings.Fields(last.Detail), " "); d != "" {
			what += " " + d
		}
		out = append(out, unit+" · "+what)
	}
	return out
}
