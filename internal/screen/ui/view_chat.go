package ui

import (
	"cmp"
	"fmt"
	"image"
	"strings"

	"gioui.org/layout"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/igannytskyi/iflow/internal/service"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// talk is a project's conversations with a model: one about the project and
// one about each task, each its own, opened when first shown.
type talk struct {
	// watched is the conversations the service has been asked to tell the
	// window about, by the folder of what each is about ("" is the
	// project), and the connection each was asked on: a service started
	// again — a deploy — knows of no watch the one before it was asked for.
	watched map[string]*service.Client
	box     widget.Editor
	// intent says the box at the foot starts a task rather than asks; it is
	// chosen per subject, and a new task's view starts in it.
	intent map[string]bool
	// asideFrom is the questions the person turned the box away from
	// answering, to ask or run instead: while a task waits for them, the
	// box answers it unless they did.
	asideFrom map[string]bool
}

// waitingOn is the question the task on view waits on the person for, if
// it waits.
func waitingOn(p *project) string {
	if !inTask(p) || p.run == nil {
		return ""
	}
	if s, ok := p.shownOf(); ok && s.live && !s.v.Finished {
		return s.v.Question
	}
	return ""
}

// answering says the box at the foot answers the question the task waits
// on: what the person writes there is what they want changed.
func (u *UI) answering(p *project) bool {
	q := waitingOn(p)
	return q != "" && !p.talk.asideFrom[q]
}

// subject is what the conversation on view is about: the folder of the
// task on view, or "" for the project.
func (u *UI) subject(p *project) string {
	if p.selected == "" || p.selected == newKey {
		return ""
	}
	s, ok := p.shownOf()
	switch {
	case !ok:
		return ""
	case s.live && s.v.Dir != "":
		return s.v.Dir
	case s.c != nil:
		return s.c.Change.Dir
	}
	return ""
}

// chatRef names the conversation about key: a task's folder, or "" for
// the project.
func chatRef(p *project, key string) protocol.ChatRef {
	return protocol.ChatRef{Project: p.path, Dir: key}
}

// chatOf is the conversation about key as the service last told it; the
// first time, the service is asked to tell the window how it stands and
// as it moves.
func (u *UI) chatOf(p *project, key string) protocol.ChatState {
	svc := p.site.client()
	if svc == nil {
		return protocol.ChatState{}
	}
	ref := chatRef(p, key)
	if p.talk.watched[key] != svc {
		if p.talk.watched == nil {
			p.talk.watched = map[string]*service.Client{}
		}
		p.talk.watched[key] = svc
		go func() { _ = svc.Talk(u.ctx, ref) }()
	}
	s, _ := svc.Chat(ref)
	return s
}

// asking says whether the box at the foot asks the model rather than starts
// a task.
func (u *UI) asking(p *project, key string) bool {
	if v, ok := p.talk.intent[key]; ok {
		return !v
	}
	return p.selected != newKey
}

// conversation is the turns so far about what is on view, above the box;
// nothing when there are none.
func (u *UI) conversation(p *project) W {
	return func(gtx C) D {
		key := u.subject(p)
		// A task's conversation is a window of its own, among the task's.
		if c := u.chatOf(p, key); inTask(p) || !u.asking(p, key) || len(c.Messages) == 0 && !c.Waiting {
			return D{}
		}
		// The conversation is as tall as the person last dragged it, never
		// taller than leaves the task above it room to be read.
		g := u.splitOf("chat", 260, 80, 4000)
		height := min(gtx.Dp(g.left), gtx.Constraints.Max.Y-gtx.Dp(160))
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx C) D { return g.grip(gtx, u) }),
			layout.Rigid(func(gtx C) D {
				gtx.Constraints = layout.Exact(image.Pt(gtx.Constraints.Max.X, max(height, gtx.Dp(60))))
				return box(u.p.Surface, u.p.Line, 8, 0, func(gtx C) D { return u.turns(gtx, p) })(gtx)
			}),
		)
	}
}

// inTask says whether p has a task on view.
func inTask(p *project) bool { return p.selected != "" && p.selected != newKey }

// turns is the conversation about what is on view, its last turn at the
// bottom of the room it is given.
func (u *UI) turns(gtx C, p *project) D {
	key := u.subject(p)
	c := u.chatOf(p, key)
	var turns []W
	for i, m := range c.Messages {
		turns = append(turns, u.turn(p, key, i, m))
	}
	if c.Waiting {
		if part := c.Partial; part != "" {
			turns = append(turns, column(6, u.markdown(strings.Split(part, "\n"))...))
		} else {
			turns = append(turns, u.text(sizeSmall, u.p.Faint, "thinking…"))
		}
	}
	if len(turns) == 0 {
		turns = append(turns, u.text(sizeSmall, u.p.Faint, "Ask below about this task — what it was handed, why it stopped, what to do."))
	}
	l := u.lists.of("chat/" + p.path + "/" + key)
	l.Axis, l.ScrollToEnd = layout.Vertical, true
	return material.List(u.th, l).Layout(gtx, len(turns), func(gtx C, i int) D {
		return layout.Inset{Top: 6, Bottom: 6, Left: gutter, Right: gutter}.Layout(gtx, turns[i])
	})
}

// turn is one message: the person's on a tinted ground, the model's plain,
// with what it cost and a way to make it a task.
func (u *UI) turn(p *project, key string, i int, m protocol.ChatMessage) W {
	if m.Role == "person" {
		return box(u.p.Sunken, colorNRGBA{}, 8, 10, u.text(sizeBody, u.p.Text, m.Text))
	}
	if m.Err {
		return u.text(sizeSmall, u.p.Fail, "the model could not answer: "+m.Text)
	}
	toIntent := u.clicks.of(fmt.Sprintf("chat/intent/%s/%s/%d", p.path, key, i))
	return func(gtx C) D {
		if u.clicked(gtx, toIntent) {
			p.task.SetText(m.Text)
			p.selected, p.item = newKey, nil
			if p.talk.intent == nil {
				p.talk.intent = map[string]bool{}
			}
			p.talk.intent[""] = true
		}
		meta := m.Model
		if m.CostUSD > 0 {
			meta += " · " + money(m.CostUSD)
		}
		var cited []W
		for n, s := range m.Sources {
			cited = append(cited, u.text(sizeSmall, u.p.Muted, fmt.Sprintf("[%d] %s — %s", n+1, cmp.Or(s.Title, s.URL), s.URL)))
		}
		return column(4,
			column(6, u.markdown(strings.Split(m.Text, "\n"))...),
			column(2, cited...),
			row(10, u.text(sizeSmall, u.p.Faint, meta), func(gtx C) D {
				return u.pressable(gtx, toIntent, false, 5, inset(2, 6, u.text(sizeSmall, u.p.Accent, "Make it an intent")))
			}),
		)(gtx)
	}
}

// modes is the choice, beside the box, between asking and starting a task.
func (u *UI) modes(p *project, key string) W {
	ask, run := u.clicks.of("chat/mode/ask/"+p.path), u.clicks.of("chat/mode/run/"+p.path)
	return func(gtx C) D {
		set := func(intent bool) {
			if p.talk.intent == nil {
				p.talk.intent = map[string]bool{}
			}
			p.talk.intent[key] = intent
		}
		q := waitingOn(p)
		aside := func(v bool) {
			if p.talk.asideFrom == nil {
				p.talk.asideFrom = map[string]bool{}
			}
			p.talk.asideFrom[q] = v
		}
		answer := u.clicks.of("chat/mode/answer/" + p.path)
		if u.clicked(gtx, answer) {
			aside(false)
		}
		if u.clicked(gtx, ask) {
			set(false)
			aside(true)
		}
		if u.clicked(gtx, run) {
			set(true)
			aside(true)
		}
		answering := u.answering(p)
		on := u.asking(p, key) && !answering
		// One switch of two, in a line: ask about it, or run an intent.
		chip := func(btn *widget.Clickable, label string, sel bool) W {
			return func(gtx C) D {
				c := u.p.Faint
				if sel {
					c = u.p.Text
				}
				return u.pressable(gtx, btn, sel, 6, inset(4, 8, u.text(sizeSmall, c, label)))
			}
		}
		chips := []W{chip(ask, "Ask", on), chip(run, "Run", !on && !answering)}
		if q != "" {
			// While the task waits, the box can answer it: what the person
			// wants changed.
			chips = append([]W{chip(answer, "Change", answering)}, chips...)
		}
		return box(u.p.Sunken, colorNRGBA{}, 8, 2, row(2, chips...))(gtx)
	}
}

// ask puts what was typed to the model, about what is on view: the
// service asks, and tells the window the answer as it is written.
func (u *UI) ask(p *project, key, text string) {
	svc, err := p.site.service()
	if err != nil {
		return
	}
	if err := svc.Ask(u.ctx, chatRef(p, key), text); err == nil {
		p.talk.box.SetText("")
	}
}
