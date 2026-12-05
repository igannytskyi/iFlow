package ui

import (
	"strings"

	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/screen/workspace"
)

// matter is something about a task a person may have to act on: a problem
// the gate found in it, or an escalation it left open.
type matter struct {
	kind, ref, text string
}

// matters is every problem and open escalation of a task, in plain words:
// the rule's code and the object's number are kept for the model, not shown.
func (u *UI) matters(p *project, c *workspace.Change) []matter {
	if c == nil {
		return nil
	}
	var out []matter
	if c.State == workspace.Checked {
		for _, f := range c.Report.Problems() {
			out = append(out, matter{"problem", f.Rule, plainly(f.Message)})
		}
	}
	if p.led != nil {
		for _, o := range p.led.Owed {
			if name, _, _ := strings.Cut(o.Ref, "#"); name == c.Name() {
				out = append(out, matter{"escalation", o.Ref, plainly(o.Ground)})
			}
		}
	}
	return out
}

// plainly is a finding without the codes it opens with.
func plainly(s string) string {
	s = strings.TrimSpace(s)
	for {
		head, rest, ok := strings.Cut(s, ": ")
		if !ok || len(head) > 12 || strings.Contains(head, " ") {
			break
		}
		s = rest // "R22: …", "CR-001-02: …"
	}
	if s != "" {
		s = strings.ToUpper(s[:1]) + s[1:]
	}
	return s
}

// mattersChip says how many problems and escalations a task has, and opens
// them; nothing when there are none.
// mattersPanel is a task's problems and escalations, each in a sentence,
// and a way to have the model explain them and offer what can be done,
// in the task's own conversation, where the person picks or says their own.
// askAbout puts a task's matters to the model in the task's conversation:
// what they mean, in a few plain words, and the ways out, numbered, for the
// person to pick one or say their own.
// strongerModel is the model a unit's executor went on to when the first
// could not carry it — an execution that names more than one model — by
// its short name; empty when every unit was carried by the first.
func strongerModel(costs []artifact.Cost) string {
	name := ""
	for _, c := range costs {
		if c.Area != 4 {
			continue
		}
		if models := strings.Split(c.Model, ", "); len(models) > 1 {
			last := models[len(models)-1]
			name = last[strings.LastIndex(last, "/")+1:]
		}
	}
	return name
}

// mark is what a task asks of the person: an answer, or a look at what
// stands in its way.
func (u *UI) mark(p *project, state string, c *workspace.Change) W {
	if state == "waiting for you" {
		return u.chip(u.p.AccentSoft, u.p.Accent, "?")
	}
	if state == "closed" || c == nil {
		return nothing
	}
	mark := ""
	for _, m := range u.matters(p, c) {
		switch {
		case m.kind == "escalation":
			mark = "?"
		case mark == "" && state != "landed":
			mark = "!"
		}
	}
	switch mark {
	case "?":
		return u.chip(u.p.NoteSoft, u.p.Note, "?")
	case "!":
		return u.chip(u.p.FailSoft, u.p.Fail, "!")
	}
	return nothing
}
