package ui

import (
	"strings"
	"time"

	"gioui.org/layout"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/igannytskyi/iflow/internal/flow"
	"github.com/igannytskyi/iflow/internal/workspace"
)

// areaTimes is when an area of a live run began and, if it has, ended.
func areaTimes(v flow.View, n int) (time.Time, time.Time) {
	var first, last time.Time
	for _, s := range v.Steps {
		if s.Area == n {
			if first.IsZero() {
				first = s.At
			}
			last = s.At
		}
	}
	if v.Areas[n] == flow.Working || v.Areas[n] == flow.Waiting {
		last = time.Now()
	}
	return first, last
}

func (u *UI) statusChip(s flow.Status) W {
	switch s {
	case flow.Working:
		return u.chip(u.p.AccentSoft, u.p.Accent, string(s))
	case flow.Waiting:
		return u.chip(u.p.NoteSoft, u.p.Note, string(s))
	case flow.Done:
		return u.chip(u.p.OKSoft, u.p.OK, string(s))
	case flow.Failed:
		return u.chip(u.p.FailSoft, u.p.Fail, string(s))
	}
	return u.chip(u.p.Sunken, u.p.Faint, "not reached")
}

// composer is the box at the foot of every view of a project: it asks a
// model about what is on view, with the conversation so far above it, or
// starts a task. While a task runs, starting another waits, and the box
// offers to stop it; asking never waits for a task.
func (u *UI) composer(p *project) W {
	return func(gtx C) D {
		key, dir := u.subject(p)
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
			u.enter(p, chatting, key, dir, text)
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
		case u.flowConfig == nil:
			hint = "No model is configured, so nothing can be asked or run from here."
		case u.client == nil && !chatting:
			hint = errNoService(u.serviceErr).Error()
		case p.failed.Load() != nil && !chatting && !busy:
			hint = *p.failed.Load()
		case answering && p.run != nil && p.run.View().Areas[5] == flow.Waiting:
			hint, label = "What does not hold, and how it should look instead — Enter sends it back.", "Send back"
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
			return u.pressable(gtx, send, false, 8, box(u.p.Accent, colorNRGBA{}, 8, 0, inset(6, 12, u.strong(sizeSmall, u.p.Surface, label))))
		}
		if busy {
			button = func(gtx C) D {
				return u.pressable(gtx, stop, false, 8, box(u.p.FailSoft, colorNRGBA{}, 8, 0, inset(6, 12, u.strong(sizeSmall, u.p.Fail, "Stop"))))
			}
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(u.conversation(p)),
			layout.Rigid(func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(10)}.Layout(gtx,
					layout.Rigid(u.modes(p, key)),
					layout.Flexed(1, box(u.p.Surface, u.p.Line, 8, 8, func(gtx C) D {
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
	if text == "" || p.run == nil {
		return
	}
	p.run.Refuse(text)
	p.ground.SetText("")
}

// enter is what Enter does in the box: asks, or starts a task.
func (u *UI) enter(p *project, chatting bool, key, dir, text string) {
	if chatting {
		u.ask(p, key, dir, text)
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
			_ = u.close(p, c, p.closeWhy.Text())
		}
		var by []W
		for _, later := range p.order {
			if later == c {
				break // only tasks after it can stand in for it
			}
			if later.Reached() == 6 {
				later := later
				btn := u.clicks.of("close/by/" + c.Change.Dir + "/" + later.Change.Dir)
				if u.clicked(gtx, btn) {
					_ = u.close(p, c, "superseded by "+later.Name()+", which landed what it was for")
				}
				by = append(by, func(gtx C) D {
					return u.pressable(gtx, btn, false, 6, box(u.p.OKSoft, colorNRGBA{}, 6, 0, inset(5, 12, u.text(sizeSmall, u.p.OK, "Superseded by "+later.Name()))))
				})
			}
		}
		parts := []W{
			u.text(sizeSmall, u.p.Muted, "Closing keeps everything it wrote and says it will not be finished; nothing it made entered the project."),
		}
		if len(by) > 0 {
			parts = append(parts, u.wrap(8, by))
		}
		parts = append(parts, func(gtx C) D {
			return layout.Flex{Gap: gtx.Dp(8), Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, box(u.p.Bg, u.p.Line, 6, 8, func(gtx C) D {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					return material.Editor(u.th, &p.closeWhy, "why it is closed").Layout(gtx)
				})),
				layout.Rigid(func(gtx C) D {
					return u.pressable(gtx, confirm, false, 6, box(u.p.Sunken, colorNRGBA{}, 6, 0, inset(6, 14, u.text(sizeSmall, u.p.Text, "Close"))))
				}))
		})
		return box(u.p.Bg, colorNRGBA{}, 6, 10, column(8, parts...))(gtx)
	}
}
