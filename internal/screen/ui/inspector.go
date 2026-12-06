package ui

import (
	"fmt"
	"path/filepath"
	"strings"

	"gioui.org/layout"
	"gioui.org/widget/material"
	"github.com/igannytskyi/iflow/internal/agent/llm"
	"github.com/igannytskyi/iflow/internal/method"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/screen/workspace"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

func (u *UI) itemDetail(p *project, c *workspace.Change, it *workspace.Item) []W {
	areaName := fmt.Sprint(it.Area)
	if a := u.model.Area(it.Area); a != nil {
		areaName = fmt.Sprintf("%02d %s", a.N, a.Name)
	}
	where := string(it.Stage) + ".md"
	switch it.Kind {
	case "Crossing":
		where = "record.md"
	case "CostRecord":
		where = artifact.CostFile
	}
	// One form for every object: what it is and what it is called, what it
	// is for, its cells as a table, what the gate says of it, and what it
	// cites and is cited by, each opened by a click.
	out := []W{column(2,
		u.text(sizeSmall, u.p.Faint, kindName(it.Kind)+" · produced in "+areaName+" · "+where),
		u.strong(sizeTitle, u.p.Text, it.ID))}
	if o := u.model.Object(it.Kind); o != nil {
		out = append(out, u.text(sizeSmall, u.p.Muted, o.What))
	}
	var cells []W
	for _, f := range it.Fields {
		if f.Value == "" {
			continue
		}
		cells = append(cells, func(gtx C) D {
			return layout.Flex{Gap: gtx.Dp(12)}.Layout(gtx,
				layout.Rigid(width(130, u.text(sizeSmall, u.p.Faint, f.Name))),
				layout.Flexed(1, u.text(sizeBody, u.p.Text, method.Plain(f.Value))))
		})
	}
	out = append(out, column(6, cells...))
	if len(it.Findings) > 0 {
		var fs []W
		for _, f := range it.Findings {
			fs = append(fs, u.finding(f))
		}
		out = append(out, column(8, append([]W{u.text(sizeSmall, u.p.Faint, "The gate says")}, fs...)...))
	} else if c.State == workspace.Checked {
		out = append(out, row(6, dot(u.p.OK, 7), u.text(sizeSmall, u.p.Muted, "The gate says nothing against it")))
	}
	if it.Kind == "Candidate" || it.Kind == "Trace" {
		unit := it.Field("Unit")
		if events, ok := u.tracesOf(c)[unit]; ok {
			out = append(out, column(6, u.text(sizeSmall, u.p.Faint, "What the executor did"),
				u.agentFeed(p, unit, events, forUnit(inArea(c.Costs, 4), unit))))
		}
	}
	out = append(out, u.links(p, "Cites", c, it.Refs))
	var citedBy []string
	for _, l := range c.Links() {
		if l[1] == it {
			citedBy = append(citedBy, l[0].ID)
		}
	}
	out = append(out, u.links(p, "Cited by", c, citedBy))
	return out
}

// finding is what the gate said, with the rule it said it under — and the
// rule's own words beside it, which is where a reader needs them.
func (u *UI) finding(f protocol.Finding) W {
	bg, fg := u.p.FailSoft, u.p.Fail
	if f.Severity == protocol.Note {
		bg, fg = u.p.NoteSoft, u.p.Note
	}
	rule := ""
	if r := u.model.Rule(f.Rule); r != nil {
		rule = r.Text
	}
	return func(gtx C) D {
		return layout.Flex{Gap: gtx.Dp(10)}.Layout(gtx,
			layout.Rigid(u.idChip(bg, fg, f.Rule)),
			layout.Flexed(1, column(2, u.text(sizeSmall, u.p.Text, f.Message), u.text(sizeSmall, u.p.Faint, rule))),
		)
	}
}

func (u *UI) links(p *project, title string, c *workspace.Change, ids []string) W {
	var ws []W
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		to, id := c.Item(id), id
		ws = append(ws, func(gtx C) D {
			if to == nil {
				return u.idChip(u.p.Sunken, u.p.Faint, id)(gtx)
			}
			btn := u.clicks.of("link/" + p.path + title + id)
			if u.clicked(gtx, btn) {
				p.item, p.handedView = to, ""
			}
			return u.pressable(gtx, btn, false, 4, u.idChip(u.p.AccentSoft, u.p.Accent, id))
		})
	}
	if len(ws) == 0 {
		ws = append(ws, u.text(sizeSmall, u.p.Faint, "nothing"))
	}
	return column(6, u.label(title), u.wrap(6, ws))
}

// objectChip is an object, opened by a click.
// agentFeed is what one unit's executor did, step by step, with what each
// model turn cost — the latest steps, or every one when opened.
func (u *UI) agentFeed(p *project, unit string, events []protocol.Event, costs []artifact.Cost) W {
	return func(gtx C) D {
		toggle := u.clicks.of("feed/" + p.path + "/" + unit)
		if u.clicked(gtx, toggle) {
			p.open[unit] = !p.open[unit]
		}
		open := p.open[unit]
		// A running account of cost is no step: what the steps cost is
		// said once, over them.
		var steps []protocol.Event
		for _, e := range events {
			if e.Kind != protocol.KindSpent {
				steps = append(steps, e)
			}
		}
		start := 0
		if !open {
			start = max(0, len(steps)-14)
		}
		summary := costLine(costs)
		if summary == "" {
			var live llm.Usage
			for _, e := range events {
				if e.Kind != protocol.KindEnded {
					live = live.Add(spentOf(e.Usage))
				}
			}
			if !live.Zero() {
				summary = usageLine(live) + " so far"
			}
		}
		// The unit is named where it is chosen, or by its window's title;
		// over its steps stands only what they cost.
		head := []layout.FlexChild{
			layout.Flexed(1, u.oneLine(sizeSmall, u.p.Muted, summary)),
		}
		if len(steps) > 14 {
			label := fmt.Sprintf("all %d steps", len(steps))
			if open {
				label = "the last steps"
			}
			head = append(head, layout.Rigid(func(gtx C) D {
				return u.pressable(gtx, toggle, false, 4, inset(1, 6, u.oneLine(sizeSmall, u.p.Accent, label)))
			}))
		}
		rows := []W{func(gtx C) D {
			return layout.Flex{Alignment: layout.Baseline, Gap: gtx.Dp(10)}.Layout(gtx, head...)
		}}
		for _, e := range steps[start:] {
			rows = append(rows, u.agentStep(e))
		}
		return column(8, rows...)(gtx)
	}
}

// agentStep is one step of an agent's, as a transcript says it: when, what it
// did — read, wrote, ran the check, said — and what of: its words whole
// where it said something, what a tool answered quieter and short.
func (u *UI) agentStep(e protocol.Event) W {
	verb, fg, lines := string(e.Kind), u.p.Text, 2
	detail := strings.TrimSpace(e.Detail)
	switch e.Kind {
	case protocol.KindCalled:
		verb = toolVerb(e.Tool)
		detail = strings.SplitN(detail, "\n", 2)[0]
		lines = 1
	case protocol.KindGot:
		verb, fg = "got", u.p.Muted
	case protocol.KindSaid:
		verb, lines = "said", 6
	case protocol.KindRefused:
		verb, fg, lines = "refused", u.p.Fail, 4
	case protocol.KindEnded:
		verb, fg = "ended", u.p.Muted
	}
	return func(gtx C) D {
		return layout.Flex{Gap: gtx.Dp(10)}.Layout(gtx,
			layout.Rigid(width(52, u.text(sizeSmall, u.p.Faint, e.At.Format("15:04:05")))),
			layout.Rigid(width(76, u.strong(sizeSmall, u.p.Muted, verb))),
			layout.Flexed(1, func(gtx C) D {
				l := material.Label(u.th, sizeSmall, detail)
				l.Color, l.MaxLines = fg, lines
				return l.Layout(gtx)
			}))
	}
}

// toolVerb is what an agent did by calling a tool, in a word or two.
func toolVerb(tool string) string {
	switch strings.ToLower(tool) {
	case "read", "read_file":
		return "read"
	case "write", "write_file", "edit", "edit_file":
		return "wrote"
	case "check", "run_check":
		return "ran the check"
	case "search", "grep":
		return "searched"
	case "list_dir", "ls":
		return "listed"
	case "cannot":
		return "said it cannot"
	}
	return strings.ReplaceAll(tool, "_", " ")
}

// tracesOf is the steps each unit's executor kept beside its candidate, as
// the service reads them.
func (u *UI) tracesOf(c *workspace.Change) map[string][]protocol.Event {
	return memo(u.docs, "traces|"+c.Change.Dir, func() map[string][]protocol.Event { return u.readTraces(c) })
}

func (u *UI) readTraces(c *workspace.Change) map[string][]protocol.Event {
	out := map[string][]protocol.Event{}
	t := u.routes.site(c.Change.Dir)
	if t == nil || t.client() == nil {
		return out
	}
	svc := t.client()
	for _, it := range c.Items {
		if it.Kind != "Candidate" {
			continue
		}
		candidate := filepath.Base(filepath.FromSlash(strings.TrimSuffix(it.Field("Stored at"), "/")))
		if events, err := svc.Trace(u.ctx, c.Change.Dir, candidate); err == nil {
			out[it.Field("Unit")] = events
		}
	}
	return out
}
