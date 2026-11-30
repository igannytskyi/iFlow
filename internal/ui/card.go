package ui

import (
	"image"
	"math"

	"gioui.org/f32"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
)

// paneGap is the ground left between panes, and round them: panes are
// cards laid on the window's ground, not cells divided by lines.
const paneGap = unit.Dp(6)

// cardRadius is how round a card's corners are.
const cardRadius = unit.Dp(10)

// paneCard lays w on a card filling the room it is given: bright where it is
// the one acted on, quieter otherwise, with a faint edge; what w draws is
// clipped to the card's corners.
func (u *UI) paneCard(active bool, w W) W {
	return func(gtx C) D {
		macro := op.Record(gtx.Ops)
		dims := w(gtx)
		call := macro.Stop()
		size := dims.Size
		if gtx.Constraints.Min.X > size.X {
			size.X = gtx.Constraints.Min.X
		}
		if gtx.Constraints.Min.Y > size.Y {
			size.Y = gtx.Constraints.Min.Y
		}
		r := gtx.Dp(cardRadius)
		bg := u.p.Card
		if active {
			bg = u.p.Surface
		}
		rect := image.Rectangle{Max: size}
		paint.FillShape(gtx.Ops, u.p.Line, clip.UniformRRect(rect, r).Op(gtx.Ops))
		inner := rect.Inset(max(gtx.Dp(1), 1))
		paint.FillShape(gtx.Ops, bg, clip.UniformRRect(inner, r-1).Op(gtx.Ops))
		defer clip.UniformRRect(inner, r-1).Push(gtx.Ops).Pop()
		call.Add(gtx.Ops)
		return D{Size: size}
	}
}

// icon is a mark drawn in strokes, size dp square: a window's controls —
// split right, split below, maximise, restore, close — and a task's: play,
// stop, and close the task.
func (u *UI) icon(kind string, size unit.Dp, c colorNRGBA) W {
	return func(gtx C) D {
		s := float32(gtx.Dp(size))
		w := float32(gtx.Dp(1.2))
		var p clip.Path
		p.Begin(gtx.Ops)
		box := func(x0, y0, x1, y1 float32) {
			p.MoveTo(f32.Pt(x0, y0))
			p.LineTo(f32.Pt(x1, y0))
			p.LineTo(f32.Pt(x1, y1))
			p.LineTo(f32.Pt(x0, y1))
			p.Close()
		}
		line := func(x0, y0, x1, y1 float32) {
			p.MoveTo(f32.Pt(x0, y0))
			p.LineTo(f32.Pt(x1, y1))
		}
		m := s * 0.12
		switch kind {
		case "split-right":
			box(m, m, s-m, s-m)
			line(s/2, m, s/2, s-m)
		case "split-down":
			box(m, m, s-m, s-m)
			line(m, s/2, s-m, s/2)
		case "maximise":
			// Two corners drawn apart: the pane grown to the window.
			line(m, s*0.42, m, m)
			line(m, m, s*0.42, m)
			line(s-m, s*0.58, s-m, s-m)
			line(s-m, s-m, s*0.58, s-m)
			line(m, m, s*0.4, s*0.4)
			line(s-m, s-m, s*0.6, s*0.6)
		case "restore":
			line(s*0.4, m, s*0.4, s*0.4)
			line(s*0.4, s*0.4, m, s*0.4)
			line(s*0.6, s-m, s*0.6, s*0.6)
			line(s*0.6, s*0.6, s-m, s*0.6)
		case "close":
			line(m*1.5, m*1.5, s-m*1.5, s-m*1.5)
			line(s-m*1.5, m*1.5, m*1.5, s-m*1.5)
		case "close-task":
			// A box crossed out: the task ended where it stands.
			box(m, m, s-m, s-m)
			line(s*0.32, s*0.32, s*0.68, s*0.68)
			line(s*0.68, s*0.32, s*0.32, s*0.68)
		}
		filled := false
		switch kind {
		case "play":
			p.MoveTo(f32.Pt(s*0.25, s*0.15))
			p.LineTo(f32.Pt(s*0.85, s/2))
			p.LineTo(f32.Pt(s*0.25, s*0.85))
			p.Close()
			filled = true
		case "stop":
			box(s*0.2, s*0.2, s*0.8, s*0.8)
			filled = true
		}
		if filled {
			paint.FillShape(gtx.Ops, c, clip.Outline{Path: p.End()}.Op())
		} else {
			paint.FillShape(gtx.Ops, c, clip.Stroke{Path: p.End(), Width: w}.Op())
		}
		n := int(s)
		return D{Size: image.Pt(n, n)}
	}
}

// spinning is a mark turning while something works: three quarters of a
// ring, at the angle the frame's time gives it.
func (u *UI) spinning(gtx C, size unit.Dp, c colorNRGBA) W {
	turn := float32(gtx.Now.UnixMilli()%1000) / 1000
	return func(gtx C) D {
		s := float32(gtx.Dp(size))
		r := s/2 - float32(gtx.Dp(1.5))
		centre := f32.Pt(s/2, s/2)
		start := turn * 2 * math.Pi
		var p clip.Path
		p.Begin(gtx.Ops)
		p.MoveTo(centre.Add(f32.Pt(r*float32(math.Cos(float64(start))), r*float32(math.Sin(float64(start))))))
		p.ArcTo(centre, centre, 1.5*math.Pi)
		paint.FillShape(gtx.Ops, c, clip.Stroke{Path: p.End(), Width: float32(gtx.Dp(1.6))}.Op())
		n := int(s)
		return D{Size: image.Pt(n, n)}
	}
}
