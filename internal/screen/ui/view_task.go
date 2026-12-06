package ui

import (
	"strings"
	"time"

	"gioui.org/layout"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/igannytskyi/iflow/internal/screen/workspace"
	"github.com/igannytskyi/iflow/internal/service"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// areaTimes is when an area of a live run began and, if it has, ended.
func areaTimes(v service.State, n int) (time.Time, time.Time) {
	var first, last time.Time
	for _, s := range v.Steps {
		if s.Area == n {
			if first.IsZero() {
				first = s.At
			}
			last = s.At
		}
	}
	if v.Areas[n] == protocol.Working || v.Areas[n] == protocol.Waiting {
		last = time.Now()
	}
	return first, last
}

// composer is the box at the foot of every view of a project: it asks a
// model about what is on view, with the conversation so far above it, or
// starts a task. While a task runs, starting another waits, and the box
// offers to stop it; asking never waits for a task.
func (u *UI) composer(p *project) W {
	return func(gtx C) D {
		key := u.subject(p)
		answering := u.answering(p)
		chatting := u.asking(p, key) && !answering
		busy := p.running() && !chatting && !answering
		ed := &p.task
		switch {
		case answering:
			// While the task waits, the box takes what the person wants
			// changed, and sends the task back with it.
			ed = &p.ground
			ed.Submit = true
		case chatting:
			ed = &p.talk.box
			ed.Submit = true
		}
		submit := func(text string) {
			if answering {
				u.sendBack(p, text)
				return
			}
			u.enter(p, chatting, key, text)
		}
		for {
			e, ok := ed.Update(gtx)
			if !ok {
				break
			}
			if s, ok := e.(widget.SubmitEvent); ok && !busy {
				u.acted = true
				submit(s.Text)
			}
		}
		send, stop := u.clicks.of("run/send/"+p.path), u.clicks.of("run/stop/"+p.path)
		if u.clicked(gtx, send) && !busy {
			submit(ed.Text())
		}
		if u.clicked(gtx, stop) && busy && p.run != nil {
			p.run.Stop()
		}
		hint := "What should change in " + p.name + "? Enter runs it."
		label := "Run"
		switch {
		case p.site.client() == nil:
			_, err := p.site.service()
			hint = err.Error()
		case p.failed.Load() != nil && !chatting && !busy:
			hint = *p.failed.Load()
		case answering && p.run != nil && p.run.View().Areas[5] == protocol.Waiting:
			hint, label = "What does not hold, and how it should look instead — Enter sends it back.", "Send back"
			if n := len(p.notes[p.run.View().Dir]); n > 0 {
				hint = "What does not hold, beside your " + plural(n, "note") + " on its lines — Enter sends it back with them."
			}
		case answering:
			hint, label = "What should change in the specification — the author rewrites it from your words. Enter sends it back.", "Send back"
		case chatting && key == "":
			hint, label = "Ask about "+p.name+" — Enter sends. Each task has its own conversation.", "Send"
		case chatting:
			hint, label = "Ask about this task — what it was handed, why it stopped, what to do. Enter sends.", "Send"
		case busy:
			hint = "A task is running in " + p.name + " — wait for it to end, or stop it, before the next."
		}
		button := func(gtx C) D {
			return u.button(send, label, true)(gtx)
		}
		if busy {
			button = func(gtx C) D {
				return u.button(stop, "Stop", false)(gtx)
			}
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(u.conversation(p)),
			layout.Rigid(func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(10)}.Layout(gtx,
					layout.Rigid(u.modes(p, key)),
					// The line written in is the ground's own, unbordered:
					// what is read above it is what stands out.
					layout.Flexed(1, box(u.p.Sunken, colorNRGBA{}, 8, 8, func(gtx C) D {
						gtx.Constraints.Min.X = gtx.Constraints.Max.X
						e := material.Editor(u.th, ed, hint)
						e.TextSize = sizeBody
						return e.Layout(gtx)
					})),
					layout.Rigid(button),
				)
			}),
		)
	}
}

// sendBack sends the task on view back with what the person wants
// changed: the author writes the specification again from their words, or
// the change is carried again from what does not hold.
func (u *UI) sendBack(p *project, text string) {
	text = strings.TrimSpace(text)
	if p.run == nil {
		return
	}
	dir := p.run.View().Dir
	notes := p.notes[dir]
	if text == "" && len(notes) == 0 {
		return
	}
	p.run.Refuse(text, notes)
	p.ground.SetText("")
	delete(p.notes, dir)
	p.noting.open = false
}

// enter is what Enter does in the box: asks, or starts a task.
func (u *UI) enter(p *project, chatting bool, key, text string) {
	if chatting {
		u.ask(p, key, text)
		if inTask(p) {
			ws := u.windowsOf(p)
			ws.do(ws.openChat) // the answer is shown where it is read
		}
		return
	}
	u.send(p, text)
}

// send starts what was typed and shows its run.
func (u *UI) send(p *project, text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	u.start(p, text)
	p.task.SetText("")
}

// closeForm is closing a task that will not be finished: why, or which
// later task does what it was for. Nothing is deleted; the record says it
// was closed, and by whom.
func (u *UI) closeForm(p *project, c *workspace.Change) W {
	return func(gtx C) D {
		confirm := u.clicks.of("close/confirm/" + c.Change.Dir)
		if u.clicked(gtx, confirm) {
			if err := u.close(p, c, p.closeWhy.Text()); err != nil {
				p.resolveErr = err.Error()
			}
		}
		cancel := u.clicks.of("close/cancel/" + c.Change.Dir)
		if u.clicked(gtx, cancel) {
			p.closing = ""
		}
		var parts []W
		var by []W
		for _, later := range supersedersOf(p, c) {
			btn := u.clicks.of("close/by/" + c.Change.Dir + "/" + later.Change.Dir)
			if u.clicked(gtx, btn) {
				if err := u.close(p, c, "superseded by "+later.Name()+", which landed what it was for"); err != nil {
					p.resolveErr = err.Error()
				}
			}
			by = append(by, func(gtx C) D {
				return u.button(btn, "Superseded by "+later.Name(), false)(gtx)
			})
		}
		if len(by) > 0 {
			parts = append(parts, u.wrap(8, by))
		}
		parts = append(parts, func(gtx C) D {
			return layout.Flex{Gap: gtx.Dp(8), Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, box(u.p.Bg, u.p.Line, 6, 7, func(gtx C) D {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					e := material.Editor(u.th, &p.closeWhy, "why it is closed — all it wrote is kept")
					e.TextSize = sizeSmall
					return e.Layout(gtx)
				})),
				layout.Rigid(func(gtx C) D {
					return u.button(confirm, "Close task", true)(gtx)
				}),
				layout.Rigid(func(gtx C) D {
					return u.pressable(gtx, cancel, false, 6, inset(5, 8, u.text(sizeSmall, u.p.Muted, "Cancel")))
				}))
		})
		return column(8, parts...)(gtx)
	}
}

// supersedersOf is the tasks that came after c and landed: what can stand
// in for it when it is closed.
func supersedersOf(p *project, c *workspace.Change) []*workspace.Change {
	var out []*workspace.Change
	for _, later := range p.order {
		if later == c {
			break // only tasks after it can stand in for it
		}
		if later.Reached() == 6 {
			out = append(out, later)
		}
	}
	return out
}

// taskControls is what can be done to the task on view as it stands, as
// marks in its progress's title: ■ stops one at work, wherever it runs;
// ▶ carries on one that stopped, from where it stopped; ⊠ closes it, once
// the person has said why.
func (u *UI) taskControls(gtx C, p *project, s shown) []W {
	mark := func(name, kind string, fg colorNRGBA, on bool, act func()) W {
		btn := u.clicks.of("task/" + name + "/" + p.path + "/" + p.selected)
		if u.clicked(gtx, btn) {
			p.resolveErr = ""
			act()
		}
		return func(gtx C) D {
			c := fg
			if fg == u.p.Faint && (on || btn.Hovered()) {
				c = u.p.Text // a quiet mark, as a window's are
			}
			return u.pressable(gtx, btn, on, 4, inset(3, 3, u.icon(kind, 13, c)))
		}
	}
	c := s.c
	switch state := s.state(p); {
	case state == "working" || state == "waiting for you":
		return []W{mark("stop", "stop", u.p.Fail, false, func() {
			if s.live && p.run != nil {
				p.run.Stop()
				return
			}
			if c != nil {
				svc, err := p.site.service()
				if err == nil {
					err = svc.Halt(u.ctx, c.Change.Dir)
				}
				if err != nil {
					p.resolveErr = err.Error()
				}
			}
		})}
	case state == "stopped" && c != nil:
		closing := p.closing == c.Change.Dir
		return []W{
			mark("resume", "play", u.p.Accent, false, func() {
				p.closing = ""
				if err := u.resume(p, c); err != nil {
					p.resolveErr = err.Error()
				}
			}),
			mark("close", "close-task", u.p.Faint, closing, func() {
				if closing {
					p.closing = ""
					return
				}
				p.closing = c.Change.Dir
				p.closeWhy.SetText("")
			}),
		}
	}
	return nil
}
