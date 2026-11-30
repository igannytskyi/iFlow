package ui

import (
	"fmt"
	"image"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gioui.org/layout"

	"github.com/igannytskyi/iflow/internal/artifact"
	"github.com/igannytskyi/iflow/internal/workspace"
)

// statsRows is what a task has cost, in a few lines; with no task, what
// the project has cost.
func (u *UI) statsRows(p *project, s shown, ok bool) []W {
	var body []W
	if ok {
		body = append(body, u.taskStats(p, s)...)
	}
	switch {
	case !ok:
		// No task is chosen: what the whole project has cost.
		body = append(body, u.projectStats(p)...)
	}
	return body
}

func (u *UI) cell(value, label string, c colorNRGBA) W {
	return width(120, column(1, u.strong(sizeTitle, c, value), u.label(label)))
}

// taskStats is what a task cost: the money, the time and the calls, at a
// glance; under it, each opened by a click, what each phase took and
// cost, the tokens and the models, and what each agent cost and was
// handed.
func (u *UI) taskStats(p *project, s shown) []W {
	t := artifact.Total(s.costs)
	spentUSD, in, cached, out := t.CostUSD, t.Input+t.CacheRead+t.CacheWrite, t.CacheRead, t.Output
	if s.live && !s.v.Spent.Zero() {
		spentUSD, in, cached, out = s.v.Spent.CostUSD, s.v.Spent.In(), s.v.Spent.CacheRead, s.v.Spent.Output
	}
	clock := "—"
	switch {
	case s.live && len(s.v.Steps) > 0:
		end := time.Now()
		if s.v.Finished {
			end = s.v.Steps[len(s.v.Steps)-1].At
		}
		clock = elapsed(end.Sub(s.v.Steps[0].At).Milliseconds())
	case t.ElapsedMS > 0:
		clock = elapsed(t.ElapsedMS)
	}
	var models []string
	for _, c := range s.costs {
		for m := range strings.SplitSeq(c.Model, ", ") {
			if m != "" && !slices.Contains(models, m) {
				models = append(models, m)
			}
		}
	}
	who := strings.Join(models, ", ")
	if who == "" {
		who = "—"
	}
	line := func(label, value string, c colorNRGBA) W {
		return func(gtx C) D {
			return layout.Flex{Alignment: layout.Baseline, Gap: gtx.Dp(8)}.Layout(gtx,
				layout.Flexed(1, u.oneLine(sizeSmall, u.p.Faint, label)),
				layout.Rigid(u.oneLine(sizeSmall, c, value)))
		}
	}
	var phases []W
	for n := 1; n <= 6; n++ {
		mine := inArea(s.costs, n)
		took := ""
		if s.live {
			if first, last := areaTimes(s.v, n); !first.IsZero() {
				took = elapsed(last.Sub(first).Milliseconds())
			}
		} else if ms := artifact.Total(mine).ElapsedMS; ms > 0 {
			took = elapsed(ms)
		}
		spent := artifact.Total(mine).CostUSD
		if took == "" && spent == 0 {
			continue
		}
		phases = append(phases, line(fmt.Sprintf("%02d %s", n, u.model.Area(n).Name), strings.TrimPrefix(took+" · "+money(spent), " · "), u.p.Text))
	}
	key := "costs/" + p.path + "/" + p.selected
	// A unit's executor that went on to a stronger model says which: the
	// person sees where the money went.
	stronger := ""
	if m := strongerModel(s.costs); m != "" {
		stronger = " · went on to " + m
	}
	return []W{
		func(gtx C) D {
			return layout.Flex{Alignment: layout.Baseline, Gap: gtx.Dp(10)}.Layout(gtx,
				layout.Rigid(u.strong(sizeTitle, u.p.Text, money(spentUSD))),
				layout.Flexed(1, u.oneLine(sizeSmall, u.p.Muted, clock+" · "+plural(len(s.costs), "call")+stronger)))
		},
		u.fold(p, key+"/phases", "By phase", "", func() []W { return phases }),
		u.fold(p, key+"/tokens", "Tokens and models", "", func() []W {
			return []W{
				line("Tokens in", tokens(in)+"  ("+tokens(cached)+" cached)", u.p.Text),
				line("Tokens out", tokens(out), u.p.Text),
				line("Handed by the framework", tokens(handed(s.costs)), u.p.Accent),
				line("Agent steps", fmt.Sprint(t.Steps), u.p.Text),
				line("Models", who, u.p.Muted),
			}
		}),
		u.fold(p, key+"/agents", "By agent", "", func() []W { return []W{u.byAgent(p, s)} }),
	}
}

// roleOf is which agent a cost record was spent by, or "" for work no
// model did — tests run, the gate asked.
func roleOf(c artifact.Cost) string {
	switch {
	case c.Turns == 0 && c.Handed == 0:
		return ""
	case strings.HasPrefix(c.What, "review"):
		return "reviewer"
	case c.Area == 1:
		return "author"
	case c.Area == 2:
		return "planner"
	case c.Area == 4:
		return "executor"
	}
	return "other"
}

// byAgent is what each kind of agent cost, and every handover, each
// opening what that agent was handed.
func (u *UI) byAgent(p *project, s shown) W {
	type sum struct {
		calls, handed, in, out int
		usd                    float64
	}
	order := []string{"author", "reviewer", "planner", "executor"}
	sums := map[string]*sum{}
	var handovers []W
	for i, c := range s.costs {
		role := roleOf(c)
		if role == "" {
			continue
		}
		if sums[role] == nil {
			sums[role] = &sum{}
		}
		t := sums[role]
		t.calls++
		t.handed += c.Handed
		t.in += c.In()
		t.out += c.Output
		t.usd += c.CostUSD
		if c.Kept == "" {
			continue
		}
		c, key := c, fmt.Sprintf("handed/%s/%d", p.path, i)
		handovers = append(handovers, func(gtx C) D {
			btn := u.clicks.of(key)
			if u.clicked(gtx, btn) {
				p.handedView, p.item = c.Kept, nil
			}
			label := c.What
			if c.Unit != "" && !strings.Contains(label, c.Unit) {
				label = c.Unit + " " + label
			}
			return u.pressable(gtx, btn, p.handedView == c.Kept, 4, stretch(inset(3, 6, func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(8)}.Layout(gtx,
					layout.Flexed(1, u.oneLine(sizeSmall, u.p.Text, label)),
					layout.Rigid(u.oneLine(sizeSmall, u.p.Accent, tokens(c.Handed))),
					layout.Rigid(u.oneLine(sizeSmall, u.p.Muted, money(c.CostUSD))))
			})))
		})
	}
	var rows []W
	for _, role := range order {
		t := sums[role]
		if t == nil {
			continue
		}
		rows = append(rows, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(8)}.Layout(gtx,
				layout.Rigid(width(70, u.strong(sizeSmall, u.p.Text, role))),
				layout.Flexed(1, u.oneLine(sizeSmall, u.p.Muted, fmt.Sprintf("%s · handed %s · in %s · out %s", plural(t.calls, "call"), tokens(t.handed), tokens(t.in), tokens(t.out)))),
				layout.Rigid(u.oneLine(sizeSmall, u.p.Text, money(t.usd))))
		})
	}
	if len(rows) == 0 {
		return nothing
	}
	out := append([]W{u.text(sizeSmall, u.p.Faint, "By agent")}, rows...)
	if len(handovers) > 0 {
		out = append(out, u.text(sizeSmall, u.p.Faint, "What each was handed — open one to read it, word for word"))
		out = append(out, handovers...)
	}
	return column(4, out...)
}

// handedPanel is one handover read whole: what the framework gave an agent,
// and nothing it did not.
func (u *UI) handedRows(s shown, kept string) []W {
	path := filepath.Join(s.c.Change.Dir, filepath.FromSlash(kept))
	lines := u.docs.read(path)
	text := strings.Join(lines, "\n")
	head := u.text(sizeSmall, u.p.Faint, "Handed — "+tokens((len(text)+3)/4)+" tokens, word for word")
	if len(lines) == 0 {
		return []W{head, u.text(sizeSmall, u.p.Faint, "not kept: work carried before handovers were kept")}
	}
	out := []W{head}
	for _, l := range lines {
		out = append(out, u.mono(sizeSmall, u.p.Text, l))
	}
	return out
}

// meter is a thin bar filled to a share of its width.
func (u *UI) meter(share float64) W {
	return func(gtx C) D {
		w, h := gtx.Constraints.Max.X, gtx.Dp(3)
		box(u.p.Sunken, colorNRGBA{}, 2, 0, func(gtx C) D { return D{Size: image.Pt(w, h)} })(gtx)
		if share > 0 {
			box(u.p.Accent, colorNRGBA{}, 2, 0, func(gtx C) D { return D{Size: image.Pt(max(int(float64(w)*share), h), h)} })(gtx)
		}
		return D{Size: image.Pt(w, h)}
	}
}

func (u *UI) projectStats(p *project) []W {
	t := tallyOf(p.ws)
	out := []W{
		u.text(sizeSmall, u.p.Faint, "Project"),
		u.wrap(8, []W{
			u.cell(money(t.spent), "spent on it", u.p.Text),
			u.cell(tokens(t.tokens), "tokens", u.p.Text),
			u.cell(fmt.Sprint(t.changes), "tasks", u.p.Text),
			u.cell(fmt.Sprint(t.landed), "landed", u.p.Text),
			u.cell(fmt.Sprintf("%d / %d", t.passing, t.checked), "pass the gate", u.p.Text),
			u.cell(fmt.Sprintf("%d / %d", t.met, t.met+t.failed+t.undecided), "criteria met", u.p.Text),
		}),
	}
	return out
}

// escalations is what the project's tasks left for a person, each opening
// the object that raised it.
func (u *UI) escalations(p *project) W {
	if p.led == nil || len(p.led.Owed) == 0 {
		return u.text(sizeSmall, u.p.Muted, "Nothing is owed: no escalation is open.")
	}
	rows := []W{u.text(sizeSmall, u.p.Faint, "Open escalations — what a task left for a person")}
	for _, o := range p.led.Owed {
		name, _, _ := strings.Cut(o.Ref, "#")
		var c *workspace.Change
		for _, x := range p.order {
			if x.Name() == name {
				c = x
			}
		}
		btn := u.clicks.of("owed/" + p.path + o.Ref)
		rows = append(rows, func(gtx C) D {
			if u.clicked(gtx, btn) && c != nil {
				p.show(c.Change.Dir, c)
				p.item = c.Item(o.Ref)
			}
			parts := []W{func(gtx C) D {
				return u.pressable(gtx, btn, false, 4, stretch(inset(5, 6, column(2,
					u.mono(sizeSmall, u.p.Note, o.Ref),
					u.text(sizeSmall, u.p.Text, o.Ground)))))
			}}
			if c != nil {
				parts = append(parts, u.resolveActions(p, c, o.Ref, o.Ground))
			}
			return column(4, parts...)(gtx)
		})
	}
	return column(4, rows...)
}

// handed is what the framework gave the models to read, before anything
// they or their provider added.
func handed(cs []artifact.Cost) int {
	n := 0
	for _, c := range cs {
		n += c.Handed
	}
	return n
}
