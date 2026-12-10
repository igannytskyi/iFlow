package rex

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// Costs is the pane of what a task spent: by area and by model, in tokens
// and money, and the whole, read again as the task goes on.
func Costs(ctx context.Context, w Watch, dir string, out io.Writer) error {
	s := &screen{out: out}
	for {
		if doc, err := w.C.Change(ctx, dir); err == nil {
			s.show(spent(doc.Costs))
		}
		if !w.next(ctx) {
			return nil
		}
	}
}

// tally is what some pieces of work spent.
type tally struct {
	pieces, in, out int
	usd             float64
}

func (t *tally) add(k protocol.Cost) {
	t.pieces++
	t.in += k.Input + k.CacheRead + k.CacheWrite
	t.out += k.Output
	t.usd += k.CostUSD
}

// spent is what the pieces of work cost: a line for each area they were
// in, a line for each model, and the whole.
func spent(costs []protocol.Cost) string {
	var b strings.Builder
	fmt.Fprintln(&b, paint(bold, "spent"))
	if len(costs) == 0 {
		fmt.Fprintln(&b, paint(dim, "  nothing yet"))
		return b.String()
	}
	var whole tally
	areas := map[int]*tally{}
	models := map[string]*tally{}
	for _, k := range costs {
		whole.add(k)
		if areas[k.Area] == nil {
			areas[k.Area] = &tally{}
		}
		areas[k.Area].add(k)
		m := cmp.Or(k.Model, k.Actor)
		if models[m] == nil {
			models[m] = &tally{}
		}
		models[m].add(k)
	}
	row := func(name string, t tally) {
		fmt.Fprintf(&b, "  %-24s %4d  %9s in %8s out  %s\n", clip(name, 24), t.pieces, tokens(t.in), tokens(t.out), paint(yellow, fmt.Sprintf("$%.3f", t.usd)))
	}
	for n := 1; n <= 6; n++ {
		if t := areas[n]; t != nil {
			row(fmt.Sprintf("%d %s", n, areaNames[n]), *t)
		}
	}
	fmt.Fprintln(&b)
	names := make([]string, 0, len(models))
	for m := range models {
		names = append(names, m)
	}
	slices.SortFunc(names, func(a, c string) int { return cmp.Compare(models[c].usd, models[a].usd) })
	for _, m := range names {
		row(m, *models[m])
	}
	fmt.Fprintf(&b, "\n  %-24s %4d  %9s in %8s out  %s\n", "the whole", whole.pieces, tokens(whole.in), tokens(whole.out), paint(yellow+bold, fmt.Sprintf("$%.3f", whole.usd)))
	return b.String()
}

// tokens is a count of tokens, short: 950, 12.4k, 1.2M.
func tokens(n int) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1_000:
		return fmt.Sprintf("%.1fk", float64(n)/1e3)
	}
	return fmt.Sprint(n)
}
