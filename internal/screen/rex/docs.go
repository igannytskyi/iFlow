package rex

import (
	"context"
	"fmt"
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

// Doc is the pane of one of a change's documents, its file in dir,
// floated over a tab: drawn whole, for Rex's own scrollback and search to
// read, and again as it is written again, looked at every so often; closed
// by q, Esc, Enter or Ctrl-C, and the floating pane with it, as Rex closes
// one whose program ended.
func Doc(ctx context.Context, dir, file string, every time.Duration, t Term) error {
	keys, err := t.keys(ctx)
	if err != nil {
		return err
	}
	defer t.close()
	s := &screen{out: t.Out}
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		s.show(strings.ReplaceAll(document(filepath.Join(dir, file)), "\n", "\r\n"))
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		case k, ok := <-keys:
			if !ok || slices.Contains(closing, k) {
				return nil
			}
		}
	}
}

// closing are the keys that close a floating pane: q, Esc, Enter, Ctrl-C.
var closing = []byte{'q', 0x1b, '\r', 0x03}

// ids are the ids of a change's objects, as its documents name them:
// CR-024-07, WU-003-01.
var ids = regexp.MustCompile(`\b[A-Z]{2,4}-\d{3}(-\d{2})?\b`)

// document is the document in file, drawn: its headings bold and the
// ids of objects in colour.
func document(file string) string {
	var b strings.Builder
	text, err := os.ReadFile(file)
	if err != nil {
		return paint(red, err.Error()) + "\n"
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
