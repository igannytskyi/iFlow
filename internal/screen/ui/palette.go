package ui

import (
	"image"
	"strconv"
	"strings"

	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

// commands is the palette of what the window can do, opened over it with
// Shift and the shortcut modifier with P: a line to type in, and what of
// the window's commands matches it, one of them marked to run on Enter.
type commands struct {
	open  bool
	focus bool // the line is to be focused when next drawn
	query widget.Editor
	at    int // the command marked among those that match
}

// command is one thing the palette can do: what it is called, a word on
// what it acts on, and the doing.
type command struct {
	name, hint string
	do         func()
}

// openCommands opens the palette empty, or closes it when it is open.
func (u *UI) openCommands() {
	c := &u.commands
	c.open = !c.open
	c.query.SingleLine, c.query.Submit = true, true
	c.query.SetText("")
	c.at = 0
	c.focus = c.open
}

// commandList is everything the palette offers now: the window's own
// actions, each project, and every task of every project.
func (u *UI) commandList() []command {
	var out []command
	if p := u.cur; p != nil {
		out = append(out, command{"New intent", p.name, func() {
			u.preferring = false
			p.selected, p.item = newKey, nil
			u.focusTask = true
		}})
	}
	out = append(out,
		command{"Settings", "", func() { u.preferring = true }},
	)
	for _, t := range u.sites {
		out = append(out, command{"Add a project", t.Name, func() { u.choose(t) }})
	}
	if u.activity {
		out = append(out, command{"View projects", "sidebar", func() { u.activity = false }})
	} else {
		out = append(out, command{"View activity", "sidebar", func() { u.activity = true }})
	}
	for _, p := range u.projects {
		out = append(out, command{"Go to " + p.name, p.path, func() {
			u.openProject(p)
			p.selected, p.item, p.foundation = "", nil, 0
		}})
	}
	for _, e := range u.everyTask() {
		out = append(out, command{e.title, e.p.name + " · " + e.state, func() { u.showIn(e.p, e.key, e.c) }})
	}
	return out
}

// matching is what of list has every word of query in its name or hint,
// whatever the case, in the order of list.
func matching(list []command, query string) []command {
	words := strings.Fields(strings.ToLower(query))
	var out []command
next:
	for _, c := range list {
		in := strings.ToLower(c.name + " " + c.hint)
		for _, w := range words {
			if !strings.Contains(in, w) {
				continue next
			}
		}
		out = append(out, c)
	}
	return out
}

// commandsShown is at most how many commands the palette lists.
const commandsShown = 12

// palette draws the open palette over the whole window: the ground under
// it dimmed and closing it when clicked, the line near the top, and what
// matches under it.
func (u *UI) palette(gtx C) D {
	c := &u.commands
	if !c.open {
		return D{}
	}
	found := matching(u.commandList(), c.query.Text())
	run := func(i int) {
		if i < 0 || i >= len(found) {
			return
		}
		c.open = false
		u.acted = true
		found[i].do()
	}
	// Up and Down move the mark; they are asked for before the line, which
	// would take them itself.
	for {
		ev, ok := gtx.Event(
			key.Filter{Focus: &c.query, Name: key.NameUpArrow},
			key.Filter{Focus: &c.query, Name: key.NameDownArrow},
		)
		if !ok {
			break
		}
		if e, ok := ev.(key.Event); ok && e.State == key.Press {
			u.acted = true
			if e.Name == key.NameUpArrow {
				c.at--
			} else {
				c.at++
			}
		}
	}
	for {
		ev, ok := c.query.Update(gtx)
		if !ok {
			break
		}
		switch ev.(type) {
		case widget.ChangeEvent:
			c.at = 0
		case widget.SubmitEvent:
			run(min(c.at, len(found)-1))
		}
	}
	if !c.open {
		return D{}
	}
	c.at = max(0, min(c.at, min(len(found), commandsShown)-1))
	if c.focus {
		c.focus = false
		gtx.Execute(key.FocusCmd{Tag: &c.query})
	}

	size := gtx.Constraints.Max
	// The ground dimmed; a click on it closes the palette.
	ground := u.clicks.of("commands/ground")
	if u.clicked(gtx, ground) {
		c.open = false
	}
	dim := u.p.Text
	dim.A = 0x30
	paint.FillShape(gtx.Ops, dim, clip.Rect{Max: size}.Op())
	func() {
		gtx := gtx
		gtx.Constraints = layout.Exact(size)
		ground.Layout(gtx, func(gtx C) D { return D{Size: size} })
	}()

	w := min(size.X-2*gtx.Dp(gutter), gtx.Dp(600))
	defer op.Offset(image.Pt((size.X-w)/2, size.Y/7)).Push(gtx.Ops).Pop()
	gtx.Constraints = layout.Constraints{Min: image.Pt(w, 0), Max: image.Pt(w, size.Y)}
	var rows []W
	rows = append(rows, inset(10, 12, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		ed := material.Editor(u.th, &c.query, "Type a command, a project or a task")
		ed.TextSize = sizeBody
		return ed.Layout(gtx)
	}), u.hairline)
	for i, f := range found[:min(len(found), commandsShown)] {
		rows = append(rows, u.commandRow(i, f, i == c.at, func() { run(i) }))
	}
	if len(found) == 0 {
		rows = append(rows, inset(10, 12, u.text(sizeSmall, u.p.Faint, "Nothing matches.")))
	}
	return u.paneCard(true, func(gtx C) D {
		// The box takes the pointer under what it holds, so that a click
		// in it does not reach the ground and close it.
		m := op.Record(gtx.Ops)
		d := column(0, rows...)(gtx)
		call := m.Stop()
		area := clip.Rect{Max: d.Size}.Push(gtx.Ops)
		event.Op(gtx.Ops, c)
		area.Pop()
		call.Add(gtx.Ops)
		return d
	})(gtx)
}

// commandRow is one command in the palette, marked when Enter would run it.
func (u *UI) commandRow(i int, f command, marked bool, run func()) W {
	return func(gtx C) D {
		btn := u.clicks.of("commands/" + strconv.Itoa(i))
		if u.clicked(gtx, btn) {
			run()
		}
		return inset(2, 6, func(gtx C) D {
			return u.pressable(gtx, btn, marked, 6, stretch(inset(6, 8, func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(12)}.Layout(gtx,
					layout.Flexed(1, u.oneLine(sizeBody, u.p.Text, f.name)),
					layout.Rigid(u.oneLine(sizeSmall, u.p.Faint, f.hint)),
				)
			})))
		})(gtx)
	}
}
