package ui

import (
	"errors"
	"path/filepath"
	"time"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/widget/material"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/screen/workspace"
	"github.com/igannytskyi/iflow/internal/service/protocol"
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
		// Either is answered here, or sent back from the box below.
		question := "Is this the change you want?"
		buttons := []W{u.button(yes, "Accept", true), u.button(edit, "Change it myself", false)}
		if assuring(s) {
			question = "Does the finished change hold?"
			whole := u.clicks.of("review/whole/" + p.path)
			if it := itemOf(s.c, "Diff"); it != nil && u.clicked(gtx, whole) {
				p.item = it
			}
			buttons = []W{u.button(whole, "Read the whole change", false), u.button(yes, "It holds — land it", true)}
		}
		judged := u.judged(s)
		head := func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(8)}.Layout(gtx,
				layout.Rigid(dot(u.p.Note, 7)),
				layout.Rigid(u.strong(sizeBody, u.p.Text, "Waiting for you")),
				layout.Flexed(1, u.oneLine(sizeBody, u.p.Muted, question)),
				layout.Rigid(row(8, buttons...)))
		}
		return column(6, append([]W{head}, judged...)...)(gtx)
	}
}

// judged is what the person is asked to judge of the finished change: each
// criterion only they can, by what it says should then be so.
func (u *UI) judged(s shown) []W {
	if !assuring(s) {
		return nil
	}
	var out []W
	for _, cr := range byPerson(s.c) {
		out = append(out, func(gtx C) D {
			return layout.Flex{Gap: gtx.Dp(8), Alignment: layout.Baseline}.Layout(gtx,
				layout.Rigid(u.idChip(u.p.Sunken, u.p.Muted, cr.ID)),
				layout.Flexed(1, u.text(sizeSmall, u.p.Text, cr.Field("Then"))))
		})
	}
	return out
}

// assuring says whether what the task waits on is the person's judgement
// of the finished change, not of its specification.
func assuring(s shown) bool { return s.status[5] == protocol.Waiting }

// byPerson is the criteria of the task c that only the person can judge.
func byPerson(c *workspace.Change) []*workspace.Item {
	if c == nil {
		return nil
	}
	var out []*workspace.Item
	for _, it := range c.Items {
		if it.Kind == "Criterion" && it.Field("Procedure") == "human" {
			out = append(out, it)
		}
	}
	return out
}

// specEditor is the change described, in a person's hands before they
// accept it. What they write becomes the description the agents build from;
// the criteria that judge it are the specification's record, and stay as
// they are — to change those, send it back.
func (u *UI) specEditor(p *project, c *workspace.Change, path string) W {
	return func(gtx C) D {
		if p.editLoaded != path {
			b, _ := p.files().ReadFile(path)
			p.docEdit.SetText(string(b))
			p.editLoaded = path
		}
		save, cancel := u.clicks.of("spec/save/"+p.path), u.clicks.of("spec/cancel/"+p.path)
		if u.clicked(gtx, cancel) {
			p.editing, p.editLoaded = "", ""
		}
		if u.clicked(gtx, save) {
			if err := u.editChange(p, c, p.docEdit.Text()); err == nil {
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
			row(10, u.button(save, "Accept with my edits", true), u.button(cancel, "Cancel", false)),
		)(gtx)
	}
}

// noSpec is a task carried before its specification was written whole:
// what it has — the intent and, where there is one, the short description
// its record held — and the offer to write the whole of it, after the fact.
func (u *UI) noSpec(p *project, s shown) W {
	return func(gtx C) D {
		write := u.clicks.of("spec/describe/" + s.c.Change.Dir)
		if u.clicked(gtx, write) && u.client != nil && !p.describing.Load() {
			p.describing.Store(true)
			p.describeErr.Store(nil)
			svc, dir := u.client, s.c.Change.Dir
			go func() {
				if err := svc.Describe(u.ctx, dir); err != nil {
					p.describeErr.Store(new(err.Error()))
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
		case u.client == nil:
		default:
			parts = append(parts, u.button(write, "Write the full specification", true),
				u.text(sizeSmall, u.p.Faint, "An author is handed what was asked, its record and the code its scope holds now, and describes the change as it was meant and built; it is recorded as written after the fact."))
		}
		if why := p.describeErr.Load(); why != nil {
			parts = append(parts, u.text(sizeSmall, u.p.Fail, *why))
		}
		return box(u.p.Surface, u.p.Line, 8, 14, column(10, parts...))(gtx)
	}
}

// editChange keeps the change described as the person wrote it: on the
// disk, or, where the service is on another machine, by the service there.
func (u *UI) editChange(p *project, c *workspace.Change, text string) error {
	if p.kept == nil {
		return artifact.EditChange(c.Change.Dir, c.Name(), text, time.Now())
	}
	if u.client == nil {
		return errors.New(u.serviceErr)
	}
	return u.client.EditChange(u.ctx, c.Change.Dir, text)
}
