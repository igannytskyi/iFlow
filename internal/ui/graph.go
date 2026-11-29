package ui

import (
	"cmp"
	"fmt"
	"image"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"github.com/igannytskyi/iflow/internal/artifact"
	"github.com/igannytskyi/iflow/internal/flow"
	"github.com/igannytskyi/iflow/internal/harness"
)

// stepper is the path as one line of its six areas, as a modern
// progress of steps draws it: a mark for each — done, at work, waiting
// for the person, stopped, not yet — on one track that fills as the areas
// are crossed, each named under its mark with what it took and cost.
// Choosing one opens it below. In a narrow pane only the area chosen is
// named; the marks still say how each stands.
func (u *UI) stepper(p *project, s shown) W {
	return func(gtx C) D {
		narrow := gtx.Constraints.Max.X < gtx.Dp(6*stepMin)
		var children []layout.FlexChild
		for n := 1; n <= 6; n++ {
			children = append(children, layout.Flexed(1, u.step(p, s, n, narrow)))
		}
		return layout.Flex{}.Layout(gtx, children...)
	}
}

// stepMin is the narrowest a step is drawn with its name.
const stepMin = 62

// step is one area on the stepper.
func (u *UI) step(p *project, s shown, n int, narrow bool) W {
	return func(gtx C) D {
		btn := u.clicks.of(fmt.Sprintf("graph/%s/%d", p.path, n))
		if u.clicked(gtx, btn) {
			p.area = n
		}
		status := s.status[n]
		chosen := p.area == n
		mine := inArea(s.costs, n)
		spent := 0.0
		for _, c := range mine {
			spent += c.CostUSD
		}
		took := ""
		if s.live {
			if first, last := areaTimes(s.v, n); !first.IsZero() {
				took = elapsed(last.Sub(first).Milliseconds())
			}
		} else if ms := artifact.Total(mine).ElapsedMS; ms > 0 {
			took = elapsed(ms)
		}
		var meta []string
		if took != "" {
			meta = append(meta, took)
		}
		if spent > 0 {
			meta = append(meta, money(spent))
		}
		return btn.Layout(gtx, func(gtx C) D {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			w := gtx.Constraints.Max.X
			mark := gtx.Dp(14)
			track := max(gtx.Dp(1.5), 1)
			// The track: from the left edge to the right, through the mark,
			// filled up to where the areas have been crossed.
			left, right := u.p.Line, u.p.Line
			if n > 1 && s.status[n-1] == flow.Done {
				left = u.p.OK
			}
			if status == flow.Done {
				right = u.p.OK
			}
			y := mark/2 - track/2
			if n > 1 {
				paint.FillShape(gtx.Ops, left, clip.Rect(image.Rect(0, y, w/2, y+track)).Op())
			}
			if n < 6 {
				paint.FillShape(gtx.Ops, right, clip.Rect(image.Rect(w/2, y, w, y+track)).Op())
			}
			st := op.Offset(image.Pt(w/2-mark/2, 0)).Push(gtx.Ops)
			u.stepMark(gtx, status, mark)
			st.Pop()
			// The name under the mark, and what the area took and cost.
			fg := u.p.Muted
			if chosen {
				fg = u.p.Text
			}
			a := u.model.Area(n)
			var lines []W
			// Named by its first word, as a step is: the whole name heads
			// the area below once it is chosen.
			if !narrow || chosen {
				name, _, _ := strings.Cut(a.Name, " ")
				lines = append(lines, u.centred(u.stepName(chosen, fg, name)))
				if len(meta) > 0 && !narrow {
					lines = append(lines, u.centred(u.oneLine(sizeSmall, u.p.Faint, strings.Join(meta, " · "))))
				}
			}
			st = op.Offset(image.Pt(0, mark+gtx.Dp(6))).Push(gtx.Ops)
			below := gtx
			below.Constraints.Min.Y = 0
			d := column(1, lines...)(below)
			st.Pop()
			h := mark + gtx.Dp(6) + d.Size.Y
			if chosen {
				// The area open below is underlined.
				paint.FillShape(gtx.Ops, u.p.Text, clip.Rect(image.Rect(w/2-gtx.Dp(12), h+gtx.Dp(4), w/2+gtx.Dp(12), h+gtx.Dp(6))).Op())
			}
			return D{Size: image.Pt(w, h+gtx.Dp(8))}
		})
	}
}

// stepName is an area's name on the stepper: cut to its width, heavier
// for the area open.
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

// centred lays w in the middle of the width it is given.
func (u *UI) centred(w W) W {
	return func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.N.Layout(gtx, w)
	}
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
