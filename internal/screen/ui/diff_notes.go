package ui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/igannytskyi/iflow/internal/method/meta"
	"github.com/igannytskyi/iflow/internal/screen/workspace"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// noting is the line of a diff a note is being written on: where it is,
// and the box the note is written in.
type noting struct {
	at   meta.LineNote // the line, all but the note
	dir  string        // the change it is a line of
	box  widget.Editor
	open bool
}

// judging says whether c is the change p's run waits on the person to
// judge, finished: the one whose lines they may write on, as what they
// write goes with it when they send it back.
func judging(p *project, c *workspace.Change) bool {
	if p == nil || c == nil || p.run == nil {
		return false
	}
	v := p.run.View()
	return !v.Finished && v.Question != "" && v.Areas[5] == protocol.Waiting && v.Dir == c.Change.Dir
}

// diffLines is a file's unified diff as the lines it shows, each with
// where it is: its number in the file as the change leaves it, or, for a
// line removed, as it stood before. The file's two headings are left out;
// a hunk's heading and the note that a file ends unterminated have no
// place, and Line 0.
func diffLines(path, unified string) []meta.LineNote {
	var out []meta.LineNote
	before, after := 0, 0
	for _, l := range strings.Split(strings.TrimRight(unified, "\n"), "\n") {
		switch {
		case l == "" || strings.HasPrefix(l, "---") || strings.HasPrefix(l, "+++"):
			continue
		case strings.HasPrefix(l, "@@"):
			before, after = hunkStarts(l)
			out = append(out, meta.LineNote{Path: path, Text: l})
		case strings.HasPrefix(l, "+"):
			out = append(out, meta.LineNote{Path: path, Line: after, Text: l})
			after++
		case strings.HasPrefix(l, "-"):
			out = append(out, meta.LineNote{Path: path, Line: before, Removed: true, Text: l})
			before++
		case strings.HasPrefix(l, `\`):
			out = append(out, meta.LineNote{Path: path, Text: l})
		default:
			out = append(out, meta.LineNote{Path: path, Line: after, Text: l})
			before++
			after++
		}
	}
	return out
}

// hunkStarts is where a hunk begins in the file before and after, from its
// heading "@@ -a,b +c,d @@".
func hunkStarts(head string) (before, after int) {
	for _, f := range strings.Fields(head) {
		n, _, _ := strings.Cut(f[min(1, len(f)):], ",")
		v, err := strconv.Atoi(n)
		if err != nil {
			continue
		}
		switch f[0] {
		case '-':
			before = v
		case '+':
			after = v
		}
	}
	return before, after
}

// sameLine says whether two notes are on the same line.
func sameLine(a, b meta.LineNote) bool {
	return a.Path == b.Path && a.Line == b.Line && a.Removed == b.Removed
}

// notedLine is one line of a diff: on a change the person is judging, a
// click on it opens a box to write a note on it, and the notes written on
// it are shown under it, each taken away again with a click.
func (u *UI) notedLine(p *project, c *workspace.Change, l meta.LineNote) W {
	plain := u.diffLine(l.Text)
	if l.Line == 0 || !judging(p, c) {
		return plain
	}
	dir := c.Change.Dir
	id := fmt.Sprintf("note/%s/%s/%d/%v", dir, l.Path, l.Line, l.Removed)
	return func(gtx C) D {
		n := &p.noting
		btn := u.clicks.of(id)
		if u.clicked(gtx, btn) {
			if n.open && n.dir == dir && sameLine(n.at, l) {
				n.open = false
			} else {
				*n = noting{at: l, dir: dir, open: true}
				n.box.SingleLine, n.box.Submit = true, true
				gtx.Execute(key.FocusCmd{Tag: &n.box})
			}
		}
		rows := []W{func(gtx C) D { return u.pressable(gtx, btn, false, 0, plain) }}
		for i, note := range p.notes[dir] {
			if !sameLine(note, l) {
				continue
			}
			rows = append(rows, u.noteRow(p, dir, i, note))
		}
		if n.open && n.dir == dir && sameLine(n.at, l) {
			rows = append(rows, u.noteBox(p))
		}
		return column(0, rows...)(gtx)
	}
}

// noteRow is a note written on a line, under it, and a way to take it
// away.
func (u *UI) noteRow(p *project, dir string, i int, note meta.LineNote) W {
	return func(gtx C) D {
		drop := u.clicks.of(fmt.Sprintf("note/drop/%s/%d", dir, i))
		if u.clicked(gtx, drop) {
			p.notes[dir] = slices.Delete(slices.Clone(p.notes[dir]), i, i+1)
			return D{}
		}
		return layout.Inset{Left: 24, Top: 2, Bottom: 4, Right: 6}.Layout(gtx,
			box(u.p.NoteSoft, colorNRGBA{}, 6, 6, func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(8)}.Layout(gtx,
					layout.Flexed(1, u.text(sizeSmall, u.p.Text, note.Note)),
					layout.Rigid(func(gtx C) D {
						return u.pressable(gtx, drop, false, 4, inset(1, 4, u.text(sizeSmall, u.p.Muted, "×")))
					}),
				)
			}))
	}
}

// noteBox is the box a note on a line is written in: Enter keeps it with
// the line, an empty one closes it.
func (u *UI) noteBox(p *project) W {
	return func(gtx C) D {
		n := &p.noting
		for {
			e, ok := n.box.Update(gtx)
			if !ok {
				break
			}
			if s, ok := e.(widget.SubmitEvent); ok {
				u.acted = true
				if said := strings.TrimSpace(s.Text); said != "" {
					note := n.at
					note.Note = said
					if p.notes == nil {
						p.notes = map[string][]meta.LineNote{}
					}
					p.notes[n.dir] = append(p.notes[n.dir], note)
				}
				n.open = false
				n.box.SetText("")
				return D{}
			}
		}
		return layout.Inset{Left: 24, Top: 2, Bottom: 4, Right: 6}.Layout(gtx,
			box(u.p.Sunken, colorNRGBA{}, 6, 6, func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				ed := material.Editor(u.th, &n.box, "A note on this line — Enter keeps it; it goes with the change when you send it back")
				ed.TextSize = sizeSmall
				return ed.Layout(gtx)
			}))
	}
}
