package ui

import (
	"cmp"
	"fmt"
	"image"
	"strings"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"

	"github.com/igannytskyi/iflow/internal/artifact"
	"github.com/igannytskyi/iflow/internal/flow"
	"github.com/igannytskyi/iflow/internal/harness"
)

// stepper is the path as one line of its six areas, as compact as a line
// of text: for each, a mark — done, at work, waiting for the person,
// stopped, not yet — its name and, quieter, what it took and cost, then a
// track to the next, filled once the area is crossed. The one shown below
// is on a tint. Too narrow for the names, the marks still say how each
// stands, and the one shown is named.
func (u *UI) stepper(p *project, s shown) W {
	return func(gtx C) D {
		narrow := gtx.Constraints.Max.X < gtx.Dp(6*stepMin)
		var children []layout.FlexChild
		for n := 1; n <= 6; n++ {
			children = append(children, layout.Flexed(1, u.step(p, s, n, narrow)))
		}
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
	}
}

// stepMin is the narrowest a step is drawn with its name.
const stepMin = 120

// step is one area on the stepper: its mark and name, then the track.
func (u *UI) step(p *project, s shown, n int, narrow bool) W {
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
		name, _, _ := strings.Cut(u.model.Area(n).Name, " ")
		fg := u.p.Muted
		if chosen {
			fg = u.p.Text
		}
		mark := func(gtx C) D {
			size := gtx.Dp(12)
			u.stepMark(gtx, status, size)
			return D{Size: image.Pt(size, size)}
		}
		label := []W{mark}
		if !narrow || chosen {
			label = append(label, u.centredName(fg, name, chosen))
			if len(meta) > 0 && !narrow {
				label = append(label, u.oneLine(sizeSmall, u.p.Faint, strings.Join(meta, " · ")))
			}
		}
		track := u.p.Line
		if status == flow.Done {
			track = u.p.OK
		}
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				return u.pressable(gtx, btn, chosen, 6, inset(3, 6, row(6, label...)))
			}),
			layout.Flexed(1, func(gtx C) D {
				if n == 6 {
					return D{Size: image.Pt(gtx.Constraints.Max.X, 0)}
				}
				w, h := gtx.Constraints.Max.X, max(gtx.Dp(1.5), 1)
				pad := gtx.Dp(4)
				paint.FillShape(gtx.Ops, track, clip.Rect(image.Rect(pad, 0, max(pad, w-pad), h)).Op())
				return D{Size: image.Pt(w, h)}
			}))
	}
}

// centredName is a step's name, heavier for the one shown.
func (u *UI) centredName(c colorNRGBA, s string, strong bool) W {
	if strong {
		return u.strong(sizeSmall, c, s)
	}
	return u.oneLine(sizeSmall, c, s)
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
