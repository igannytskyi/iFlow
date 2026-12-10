package rex

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A change's documents are named above the one shown — the specification
// first — and the one whose name is typed is shown; its headings are bold
// and the ids of objects in colour.
func TestTheDocumentTypedIsShown(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for name, text := range map[string]string{"00-intent.md": "# Intent\nshout\n", "01-specification.md": "# Specification\n- CR-001-01 shouts\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	typed, typing := io.Pipe()
	out := &written{}
	go func() { _ = Docs(ctx, dir, time.Millisecond, out, typed) }()
	until(t, out, paint(bold+cyan, "Specification"))
	until(t, out, paint(yellow, "CR-001-01"))
	until(t, out, paint(dim, " 0 intent "))
	_, _ = io.WriteString(typing, "intent\n")
	until(t, out, paint(bold+cyan, "Intent"))
	if !strings.Contains(out.String(), paint(inverse+bold, " 0 intent ")) {
		t.Errorf("the intent shown is not marked:\n%q", out.String())
	}
}
