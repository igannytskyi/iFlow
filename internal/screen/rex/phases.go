package rex

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/igannytskyi/iflow/internal/service"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// Phases is the pane of how an intent's areas stand and what it spent: a
// row for each area, its mark and the tokens and money spent in it; the
// whole; what each model spent; and, while it stands stopped, why, as its
// record says. It is read again as the run carrying
// the intent moves, and every look where none does.
func Phases(ctx context.Context, w Watch, dir string, t *Term) error {
	s := &screen{out: t.Out}
	watched := ""
	for {
		run, err := carrying(ctx, w.C, dir)
		if err != nil {
			return err
		}
		if run != "" && run != watched {
			if err := w.C.Watch(ctx, run); err != nil {
				return err
			}
			watched = run
		}
		if doc, err := w.C.Change(ctx, dir); err == nil {
			st, live := w.C.Run(run)
			width, height := t.size()
			drawn := phasesDrawn(standings(doc.Change, st, live && run != ""), doc.Costs, width)
			if why := stoppedFor(doc); why != "" {
				drawn += "\n\n" + whyDrawn(why, width, height-strings.Count(drawn, "\n")-3)
			}
			s.show(drawn)
		}
		if !w.next(ctx) {
			return nil
		}
	}
}

// stoppedFor is why the intent stopped, as its record says, while it
// stands stopped; "" where it does not.
func stoppedFor(doc protocol.ChangeDoc) string {
	if doc.Change.State != protocol.Stopped {
		return ""
	}
	for _, x := range slices.Backward(doc.Record) {
		if x.Stage == "stopped" {
			return x.Note
		}
	}
	return ""
}

// whyDrawn is why the intent stopped, as the record has it — the detail
// the chat leaves out — wrapped to width, in at most rows rows.
func whyDrawn(why string, width, rows int) string {
	out := []string{paint(red+bold, "why it stopped")}
	for _, l := range strings.Split(why, "\n") {
		r := []rune(l)
		for len(r) > width && width > 0 {
			out = append(out, string(r[:width]))
			r = r[width:]
		}
		out = append(out, string(r))
	}
	if rows > 0 && len(out) > rows {
		out = append(out[:rows-1], "…")
	}
	for i := 1; i < len(out); i++ {
		out[i] = paint(dim, out[i])
	}
	return strings.Join(out, "\n")
}

// standings is how each area of the intent stands: as the run carrying it
// tells it, where live; as its folder says, where not — areas up to the
// one it reached done, the one it stopped in stopped.
func standings(ch protocol.Change, st service.State, live bool) [7]protocol.Status {
	if live {
		return st.Areas
	}
	var out [7]protocol.Status
	for n := 1; n <= 6; n++ {
		switch {
		case n == ch.Stopped:
			out[n] = protocol.Failed
		case n <= ch.Reached:
			out[n] = protocol.Done
		default:
			out[n] = protocol.Idle
		}
	}
	return out
}

// tally is what some pieces of work spent: tokens read, cached ones
// among them, and written, and money.
type tally struct {
	in, out int
	usd     float64
}

func (t *tally) add(k protocol.Cost) {
	t.in += k.Input + k.CacheRead + k.CacheWrite
	t.out += k.Output
	t.usd += k.CostUSD
}

// phasesDrawn is the pane, each row cut to width.
func phasesDrawn(areas [7]protocol.Status, costs []protocol.Cost, width int) string {
	var whole tally
	byArea := [7]tally{}
	models := map[string]*tally{}
	for _, k := range costs {
		whole.add(k)
		if k.Area >= 1 && k.Area <= 6 {
			byArea[k.Area].add(k)
		}
		if k.Model == "" {
			continue // a tool's work, as a test run: no model spent it
		}
		if models[k.Model] == nil {
			models[k.Model] = &tally{}
		}
		models[k.Model].add(k)
	}
	var rows []string
	line := func(s string) { rows = append(rows, s) }
	figures := func(t tally) string {
		if t == (tally{}) {
			return ""
		}
		return fmt.Sprintf("%5s %5s %s", tokens(t.in), tokens(t.out), paint(yellow, fmt.Sprintf("$%.3f", t.usd)))
	}
	line(paint(dim, fmt.Sprintf("%-11s %5s %5s", "", "in", "out")))
	for n := 1; n <= 6; n++ {
		line(mark(areas[n]) + " " + fmt.Sprintf("%-9s", areaNames[n]) + " " + figures(byArea[n]))
	}
	line("")
	line(paint(bold, fmt.Sprintf("%-11s", "whole")) + " " + cmp.Or(figures(whole), paint(dim, "nothing spent yet")))
	if len(models) > 0 {
		line("")
		names := make([]string, 0, len(models))
		for m := range models {
			names = append(names, m)
		}
		slices.SortFunc(names, func(a, c string) int { return cmp.Compare(models[c].usd, models[a].usd) })
		for _, m := range names {
			line("  " + paint(dim, clip(shortModel(m), max(1, width-12))) + " " + paint(yellow, fmt.Sprintf("$%.3f", models[m].usd)))
		}
	}
	for i, r := range rows {
		rows[i] = clipShown(r, width)
	}
	return strings.Join(rows, "\n")
}

// clipShown is l cut to n cells as they are shown, the escapes that
// colour it counted as none and kept whole.
func clipShown(l string, n int) string {
	var b strings.Builder
	shown := 0
	for i := 0; i < len(l); {
		if l[i] == 0x1b {
			end := strings.IndexByte(l[i:], 'm')
			if end < 0 {
				break
			}
			b.WriteString(l[i : i+end+1])
			i += end + 1
			continue
		}
		r, size := utf8.DecodeRuneInString(l[i:])
		if shown == n {
			return b.String() + reset
		}
		b.WriteRune(r)
		shown++
		i += size
	}
	return b.String()
}

// shortModel is a model's name without its provider's path.
func shortModel(m string) string {
	return m[strings.LastIndex(m, "/")+1:]
}

// mark is how an area standing so is drawn.
func mark(s protocol.Status) string {
	switch s {
	case protocol.Done:
		return paint(green, "✓")
	case protocol.Working:
		return paint(yellow, "●")
	case protocol.Waiting:
		return paint(magenta, "?")
	case protocol.Failed:
		return paint(red, "✗")
	}
	return paint(dim, "·")
}

// tokens is a count of tokens in at most five cells: 950, 12.4k, 562k,
// 1.7M, 11M.
func tokens(n int) string {
	switch {
	case n >= 10_000_000:
		return fmt.Sprintf("%.0fM", float64(n)/1e6)
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 100_000:
		return fmt.Sprintf("%.0fk", float64(n)/1e3)
	case n >= 1_000:
		return fmt.Sprintf("%.1fk", float64(n)/1e3)
	}
	return fmt.Sprint(n)
}
