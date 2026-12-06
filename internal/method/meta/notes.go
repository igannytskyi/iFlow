package meta

import (
	"fmt"
	"strings"
)

// LineNote is what the person wrote on one line of a change's diff while
// they judged it: the file, the line's number in it — in the file as the
// change leaves it, or, for a line the change removed, as it stood before —
// the line as it reads, and what they said of it.
type LineNote struct {
	Path    string `json:"path"`
	Line    int    `json:"line"`
	Removed bool   `json:"removed,omitempty"`
	Text    string `json:"text"`
	Note    string `json:"note"`
}

// String is the note as one line: where, the line itself, and what was
// said of it.
func (n LineNote) String() string {
	where := fmt.Sprintf("%s:%d", n.Path, n.Line)
	if n.Removed {
		where += " (a line the change removed)"
	}
	return fmt.Sprintf("%s `%s`: %s", where, strings.TrimSpace(n.Text), n.Note)
}

// WithNotes is what the person said, followed by what they wrote on the
// lines of the change, one line each; said alone where they wrote on none.
func WithNotes(said string, notes []LineNote) string {
	if len(notes) == 0 {
		return said
	}
	var b strings.Builder
	b.WriteString(strings.TrimSpace(said))
	if b.Len() > 0 {
		b.WriteString("\n\n")
	}
	b.WriteString("On the lines of the change:")
	for _, n := range notes {
		b.WriteString("\n- " + n.String())
	}
	return b.String()
}
