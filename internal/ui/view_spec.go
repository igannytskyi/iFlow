package ui

import (
	"os"
	"path/filepath"
	"time"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/igannytskyi/iflow/internal/artifact"
	"github.com/igannytskyi/iflow/internal/flow"
	"github.com/igannytskyi/iflow/internal/workspace"
)

// specDoc is the specification as a document: its words, or the person's
// editor while they change it with their own hands.
func (u *UI) specDoc(p *project, s shown) []W {
	c := s.c
	if c == nil {
		return []W{u.strong(sizeTitle, u.p.Text, s.title()), u.text(sizeSmall, u.p.Faint, "being written…")}
	}
	path := filepath.Join(c.Change.Dir, artifact.ChangeFile)
	if p.editing == c.Change.Dir {
		return []W{u.specEditor(p, c, path)}
	}
	if !u.docs.exists(path) {
		// Without a document of its own, the intent is all there is to show
		// of what was wanted.
		return []W{u.strong(sizeTitle, u.p.Text, s.title()), u.noSpec(p, s)}
	}
	return u.prose(path, "")
}

// waitingBar is the question the task waits on, in one band over its
// progress, with the answers that need no words: accept, or change the
// specification with one's own hands. What the person wants changed they
// write in the box at the foot, which answers while the task waits.
func (u *UI) waitingBar(p *project, s shown) W {
	return func(gtx C) D {
		yes, edit := u.clicks.of("review/yes/"+p.path), u.clicks.of("spec/edit/"+p.path)
		if u.clicked(gtx, yes) {
			p.run.Accept()
		}
		if u.clicked(gtx, edit) && s.c != nil {
			p.editing = s.c.Change.Dir
			p.area = 1
			if it := itemOf(s.c, "Specification"); it != nil {
				p.item, p.handedView = it, ""
			}
			gtx.Execute(key.FocusCmd{Tag: &p.docEdit})
		}
		// The specification asks whether it is the change wanted; assurance
		// whether the finished change holds what only the person can judge.
		title, or := "Waiting for you — is this the change you want?", "or write below what to change"
		buttons := []W{
			u.button(yes, "Accept — run the rest", u.p.OK, u.p.Surface),
			u.button(edit, "Change it myself", u.p.AccentSoft, u.p.Accent),
		}
		if s.status[5] == flow.Waiting {
			title, or = "Waiting for you — does the finished change hold?", "or write below what does not"
			buttons = []W{u.button(yes, "It holds — land it", u.p.OK, u.p.Surface)}
		}
		return box(u.p.NoteSoft, colorNRGBA{}, 8, 10, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(12)}.Layout(gtx,
				layout.Flexed(1, column(2,
					u.strong(sizeBody, u.p.Note, title),
					u.oneLine(sizeSmall, u.p.Muted, s.v.Question))),
				layout.Rigid(row(8, buttons...)),
				layout.Rigid(u.text(sizeSmall, u.p.Note, or+" ↓")))
		})(gtx)
	}
}

// specActions is what can be done with a specification no longer waiting.
// specEditor is the change described, in a person's hands before they
// accept it. What they write becomes the description the agents build from;
// the criteria that judge it are the specification's record, and stay as
// they are — to change those, send it back.
func (u *UI) specEditor(p *project, c *workspace.Change, path string) W {
	return func(gtx C) D {
		if p.editLoaded != path {
			b, _ := os.ReadFile(path)
			p.docEdit.SetText(string(b))
			p.editLoaded = path
		}
		save, cancel := u.clicks.of("spec/save/"+p.path), u.clicks.of("spec/cancel/"+p.path)
		if u.clicked(gtx, cancel) {
			p.editing, p.editLoaded = "", ""
		}
		if u.clicked(gtx, save) {
			if err := os.WriteFile(path, []byte(p.docEdit.Text()), 0o644); err == nil {
				_ = artifact.Record{Name: c.Name(), Dir: c.Change.Dir}.Append(artifact.Crossing{At: time.Now().Format("2006-01-02"),
					Stage: "specification", Object: artifact.ChangeFile, Note: "the change described, edited by its person before acceptance"})
				p.editing, p.editLoaded = "", ""
				if p.run != nil {
					p.run.Accept()
				}
			}
		}
		return column(8,
			u.text(sizeSmall, u.p.Muted, "Your edits become what the agents build from. The criteria that judge it stay as they are; to change those, send it back with notes instead."),
			box(u.p.Surface, u.p.Accent, 8, 12, func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				ed := material.Editor(u.th, &p.docEdit, "")
				ed.Font.Typeface = monoFace
				ed.TextSize = sizeSmall
				return ed.Layout(gtx)
			}),
			row(10, u.button(save, "Accept with my edits", u.p.OK, u.p.Surface), u.button(cancel, "Cancel", u.p.Sunken, u.p.Text)),
		)(gtx)
	}
}

// reviewLeft is what the reviewing agent still found, its questions for
// the person apart from its findings.
// button is a pressable label on a colour.
func (u *UI) button(btn *widget.Clickable, label string, bg, fg colorNRGBA) W {
	return func(gtx C) D {
		return u.pressable(gtx, btn, false, 8, box(bg, colorNRGBA{}, 8, 0, inset(8, 16, u.strong(sizeBody, fg, label))))
	}
}

// small is a pressable label on a colour, sized for a line of actions.
// noSpec is a task carried before its specification was written whole:
// what it has — the intent and, where there is one, the short description
// its record held — and the offer to write the whole of it, after the fact.
func (u *UI) noSpec(p *project, s shown) W {
	return func(gtx C) D {
		write := u.clicks.of("spec/describe/" + s.c.Change.Dir)
		if u.clicked(gtx, write) && u.flowConfig != nil && !p.describing.Load() {
			p.describing.Store(true)
			cfg, repo, dir := *u.flowConfig, p.path, s.c.Change.Dir
			go func() {
				if err := flow.Describe(u.ctx, cfg, repo, dir); err != nil {
					p.describeErr = err.Error()
				}
				p.describing.Store(false)
				p.stale.Store(true)
				u.invalidate()
			}()
		}
		parts := []W{
			u.text(sizeBody, u.p.Muted, "This task was carried before a specification was written whole, so it has only what is above and its record below."),
		}
		if old := u.prose(filepath.Join(s.c.Change.Dir, "01-specification.md"), "## The change"); len(old) > 0 {
			parts = append(parts, column(8, old...))
		}
		switch {
		case p.describing.Load():
			parts = append(parts, u.text(sizeSmall, u.p.Accent, "writing the specification from what was asked, its record and the code as it stands…"))
		case u.flowConfig == nil:
		default:
			parts = append(parts, u.button(write, "Write the full specification", u.p.AccentSoft, u.p.Accent),
				u.text(sizeSmall, u.p.Faint, "An author is handed what was asked, its record and the code its scope holds now, and describes the change as it was meant and built; it is recorded as written after the fact."))
		}
		if p.describeErr != "" {
			parts = append(parts, u.text(sizeSmall, u.p.Fail, p.describeErr))
		}
		return box(u.p.Surface, u.p.Line, 8, 14, column(10, parts...))(gtx)
	}
}
