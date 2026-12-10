package rex

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// doc is one of a change's documents: what the pane calls it, and its file.
type doc struct{ name, file string }

// documents are a change's documents, in the order of its path.
var documents = []doc{
	{"intent", "00-intent.md"},
	{"spec", "01-specification.md"},
	{"plan", "02-plan.md"},
	{"admission", "03-admission.md"},
	{"execution", "04-execution.md"},
	{"assurance", "05-assurance.md"},
	{"landing", "06-landing.md"},
	{"record", "record.md"},
	{"change", "change.md"},
}

// Docs is the pane of a change's documents: one shown whole — the
// specification first, where there is one — and the others named above
// it, each shown when its name or number is typed; drawn again as the
// document is written again, looked at every so often. Rex's own scrollback and search read it.
func Docs(ctx context.Context, dir string, every time.Duration, out io.Writer, in io.Reader) error {
	typed := make(chan string)
	go func() {
		sc := bufio.NewScanner(in)
		for sc.Scan() {
			select {
			case typed <- strings.TrimSpace(sc.Text()):
			case <-ctx.Done():
				return
			}
		}
	}()
	s := &screen{out: out}
	shown := ""
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		have := present(dir)
		if shown == "" || !slices.ContainsFunc(have, func(d doc) bool { return d.name == shown }) {
			shown = "spec"
			if !slices.ContainsFunc(have, func(d doc) bool { return d.name == shown }) && len(have) > 0 {
				shown = have[0].name
			}
		}
		s.show(document(dir, have, shown))
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		case t := <-typed:
			for i, d := range have {
				if t == d.name || t == fmt.Sprint(i) {
					shown = d.name
					s.last = ""
				}
			}
		}
	}
}

// present is the documents the change in dir has written.
func present(dir string) []doc {
	var out []doc
	for _, d := range documents {
		if _, err := os.Stat(filepath.Join(dir, d.file)); err == nil {
			out = append(out, d)
		}
	}
	return out
}

// ids are the ids of a change's objects, as its documents name them:
// CR-024-07, WU-003-01.
var ids = regexp.MustCompile(`\b[A-Z]{2,4}-\d{3}(-\d{2})?\b`)

// document is the document named shown, drawn: the names of the others
// above it, the one shown marked, then its text, its headings bold and
// the ids of objects in colour.
func document(dir string, have []doc, shown string) string {
	var b strings.Builder
	for i, d := range have {
		label := fmt.Sprintf(" %d %s ", i, d.name)
		if d.name == shown {
			label = paint(inverse+bold, label)
		} else {
			label = paint(dim, label)
		}
		b.WriteString(label)
	}
	b.WriteString(paint(dim, "   type a name or number to show it\n\n"))
	i := slices.IndexFunc(have, func(d doc) bool { return d.name == shown })
	if i < 0 {
		return b.String() + paint(dim, "nothing is written yet\n")
	}
	text, err := os.ReadFile(filepath.Join(dir, have[i].file))
	if err != nil {
		return b.String() + paint(red, err.Error()) + "\n"
	}
	fenced := false
	for _, line := range strings.Split(string(text), "\n") {
		switch {
		case strings.HasPrefix(line, "```"):
			fenced = !fenced
			line = paint(dim, line)
		case fenced:
			line = paint(dim, line)
		case strings.HasPrefix(line, "# "):
			line = paint(bold+cyan, strings.TrimPrefix(line, "# "))
		case strings.HasPrefix(line, "#"):
			line = paint(bold, strings.TrimLeft(line, "# "))
		default:
			line = ids.ReplaceAllStringFunc(line, func(id string) string { return paint(yellow, id) })
		}
		fmt.Fprintln(&b, line)
	}
	return b.String()
}
