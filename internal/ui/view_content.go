package ui

import (
	"fmt"

	"gioui.org/layout"
)

// content is what an area hands on, as the thing itself rather than its
// record: the plan and its tickets, the prior state captured, what each
// unit changed, the output the verdicts rest on, what entered. The record —
// the method's metadata about it — is drawn under it, apart.
// fold is a titled block opened with a click.
func (u *UI) fold(p *project, key, title, note string, body func() []W) W {
	return func(gtx C) D {
		btn := u.clicks.of("fold/" + key)
		if u.clicked(gtx, btn) {
			p.open[key] = !p.open[key]
		}
		mark := "▸"
		if p.open[key] {
			mark = "▾"
		}
		head := func(gtx C) D {
			return u.pressable(gtx, btn, false, 4, stretch(inset(4, 6, func(gtx C) D {
				return layout.Flex{Gap: gtx.Dp(8), Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(u.text(sizeSmall, u.p.Muted, mark)),
					layout.Flexed(1, u.oneLine(sizeBody, u.p.Text, title)),
					layout.Rigid(u.oneLine(sizeSmall, u.p.Muted, note)))
			})))
		}
		if !p.open[key] {
			return head(gtx)
		}
		return column(4, head, box(u.p.Surface, u.p.Line, 6, 10, column(2, body()...)))(gtx)
	}
}

// code is a file's lines as they are, at most limit of them.
func (u *UI) code(file string, limit int) []W {
	lines := u.lines(file)
	var out []W
	for i, l := range lines {
		if i == limit {
			out = append(out, u.text(sizeSmall, u.p.Faint, fmt.Sprintf("… %d more lines", len(lines)-limit)))
			break
		}
		out = append(out, u.mono(sizeSmall, u.p.Text, l))
	}
	return out
}

// lines is a file's lines without the newline that ends the last.
func (u *UI) lines(file string) []string {
	l := u.docs.read(file)
	for len(l) > 0 && l[len(l)-1] == "" {
		l = l[:len(l)-1]
	}
	return l
}

// candidateFiles is every file a candidate holds, kept until something
// changes.
type diffResult struct {
	added, removed int
	lines          []diffLine
}

// diffLine is one line of a difference: kept, added or removed.
type diffLine struct {
	op   byte // ' ', '+', '-', or '~' for lines folded away
	text string
}

// diff is what changed from a to b, as lines with three of context around
// each change, and how many lines each side gained and lost.
