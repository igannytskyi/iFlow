package ui

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gioui.org/layout"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/screen/workspace"
	"github.com/igannytskyi/iflow/internal/service/protocol"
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
	spentUSD := t.CostUSD
	if s.live && !s.v.Spent.Zero() {
		spentUSD = s.v.Spent.CostUSD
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
			var out []W
			for _, f := range taskTokenFigures(s.costs, s.live, s.v.Spent) {
				c := u.p.Text
				if f[0] == protocol.TokensRead {
					c = u.p.Accent
				}
				out = append(out, line(f[0], f[1], c))
			}
			return append(out,
				line("Handed by the framework", tokens(handed(s.costs)), u.p.Accent),
				line("Agent steps", fmt.Sprint(t.Steps), u.p.Text),
				line("Models", who, u.p.Muted),
			)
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
func (u *UI) projectStats(p *project) []W {
	t := tallyOf(p.ws)
	out := []W{
		u.text(sizeSmall, u.p.Faint, "Project"),
		u.wrap(8, []W{
			u.cell(money(t.spent), "spent on it", u.p.Text),
			u.cell(tokenFigure(t.fresh, t.changes > 0), protocol.TokensFresh, u.p.Text),
			u.cell(tokenFigure(t.read, t.changes > 0), protocol.TokensCacheRead, u.p.Text),
			u.cell(tokenFigure(t.write, t.changes > 0), protocol.TokensCacheWrite, u.p.Text),
			u.cell(tokenFigure(t.out, t.changes > 0), protocol.TokensOut, u.p.Text),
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

// taskTokenFigures is the four token figures a task shows, apart, each
// under the name it is shown under — what was read fresh, read from cache
// and written to cache, and what came out — then the total, which counts
// every turn's read. A figure nothing is recorded for shows — rather than
// zero, and where the task is running the cache write among them is read
// from that same running spend and not from the records.
func taskTokenFigures(cs []artifact.Cost, live bool, spent protocol.Usage) [][2]string {
	f := taskFigures(cs, live, spent)
	return [][2]string{
		{protocol.TokensFresh, tokenFigure(f.fresh, f.known)},
		{protocol.TokensCacheRead, tokenFigure(f.read, f.known)},
		{protocol.TokensCacheWrite, tokenFigure(f.write, f.known)},
		{protocol.TokensOut, tokenFigure(f.out, f.known)},
		{protocol.TokensRead, tokenFigure(f.total(), f.known)},
	}
}

// projectTokenFigures is the four token figures a project shows, apart,
// each the sum of that field over its tasks, under the names the window
// uses.
func projectTokenFigures(ws *workspace.Workspace) [][2]string {
	f := tallyOf(ws).figures()
	return [][2]string{
		{protocol.TokensFresh, tokenFigure(f.fresh, f.known)},
		{protocol.TokensCacheRead, tokenFigure(f.read, f.known)},
		{protocol.TokensCacheWrite, tokenFigure(f.write, f.known)},
		{protocol.TokensOut, tokenFigure(f.out, f.known)},
	}
}

// statsFigures is the four token figures of a task or a project, apart:
// what was read fresh, read from cache and written to cache, and what came
// out; and whether anything is recorded for them at all.
type statsFigures struct {
	fresh, read, write, out int
	known                   bool
}

// total is every turn's read: fresh input, cache read and cache write
// together, plus output.
func (f statsFigures) total() int { return f.fresh + f.read + f.write + f.out }

// taskFigures is the four figures a task shows, apart: its live spent
// figures where it is running and has spent tokens — the cache write among
// them read from that same spend and not from the records — and otherwise
// the sum of each field over its cost records.
func taskFigures(cs []artifact.Cost, live bool, spent protocol.Usage) statsFigures {
	if live && !spent.Zero() {
		return statsFigures{fresh: spent.Input, read: spent.CacheRead, write: spent.CacheWrite, out: spent.Output, known: true}
	}
	if len(cs) == 0 {
		return statsFigures{}
	}
	f := statsFigures{known: true}
	for _, c := range cs {
		f.fresh += c.Input
		f.read += c.CacheRead
		f.write += c.CacheWrite
		f.out += c.Output
	}
	return f
}

// sumFigures is each figure the sum of that field over the figures given.
func sumFigures(fs []statsFigures) statsFigures {
	f := statsFigures{known: len(fs) > 0}
	for _, x := range fs {
		f.fresh += x.fresh
		f.read += x.read
		f.write += x.write
		f.out += x.out
	}
	return f
}

// figures is the four figures a project shows, each the sum of that field
// over its tasks.
func (t tally) figures() statsFigures {
	return statsFigures{fresh: t.fresh, read: t.read, write: t.write, out: t.out, known: t.changes > 0}
}
