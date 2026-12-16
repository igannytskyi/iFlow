package rex

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// plain is s without its colours.
func plain(s string) string { return regexp.MustCompile("\x1b\\[[0-9;]*m").ReplaceAllString(s, "") }

// A row picked is drawn over the soft background to the pane's edge, its
// own colours kept, with no mark of its own.
func TestARowPickedIsDrawnOverASoftBackground(t *testing.T) {
	t.Parallel()
	got := highlit(" "+paint(blue, "spec"), 10)
	if !strings.HasPrefix(got, picked) || !strings.Contains(got, reset+picked) || plain(got) != " spec     " {
		t.Errorf("the row picked is drawn %q", got)
	}
}

// The intents still open are listed by project, each marked with how it
// stands; this tab's has beneath it what it waits on, how much its
// worktree changes and each document it has, each opening what it says;
// the others open their tabs.
func TestTheIntentsAreListedByProjectThisOnesDocumentsBeneathIt(t *testing.T) {
	t.Parallel()
	here := filepath.Join(t.TempDir(), "changes", "shout")
	if err := os.MkdirAll(here, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(here, "01-specification.md"), []byte("# spec\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ps := []protocol.Project{
		{Name: "greeter", Changes: []protocol.Change{
			{Dir: here, State: protocol.Carried},
			{Dir: "/g/changes/whisper", State: protocol.Stopped},
			{Dir: "/g/changes/sing", State: protocol.Landed},
		}},
		{Name: "idle"},
		{Name: "docs", Changes: []protocol.Change{{Dir: "/d/changes/typo", State: protocol.Carried}}},
	}
	runs := []protocol.RunSummary{{Dir: here, Question: "Accept the specification?"}, {Dir: "/d/changes/typo"}}
	size := func(dir string) (int, int, bool) { return 42, 7, dir == here }
	var got []string
	var to []target
	for _, r := range intentRows(ps, runs, here, size, nil, 40) {
		got = append(got, plain(r.text))
		to = append(to, r.to)
	}
	want := []string{"+ New intent", "", "── greeter ──", "● shout", "  Accept the specification?", "  +42 −7", "  spec", "✗ whisper", "▸ Completed (1)", "", "── docs ──", "◐ typo"}
	if !slices.Equal(got, want) {
		t.Fatalf("the list is\n%q\nnot\n%q", got, want)
	}
	wantTo := []target{{made: true}, {}, {}, {dir: here}, {chat: true}, {}, {doc: "01-specification.md"}, {dir: "/g/changes/whisper"}, {completed: "greeter"}, {}, {}, {dir: "/d/changes/typo"}}
	if !slices.Equal(to, wantTo) {
		t.Errorf("the rows open %v", to)
	}
	for _, r := range intentRows(ps, runs, here, size, map[string]bool{"greeter": true}, 8) {
		if n := len([]rune(plain(r.text))); n > 7 {
			t.Errorf("%q is wider than a pane of 8 less the cursor", plain(r.text))
		}
	}
}

// A project's completed intents, shown, are beneath its open ones: those
// that landed told from those closed, each opening what it came to; a
// project whose every intent is completed is listed for them.
func TestCompletedIntentsAreListedWhereTheyAreShown(t *testing.T) {
	t.Parallel()
	ps := []protocol.Project{{Name: "greeter", Changes: []protocol.Change{
		{Dir: "/g/changes/sing", State: protocol.Landed}, {Dir: "/g/changes/hum", State: protocol.Closed}}}}
	var got []string
	var to []target
	for _, r := range intentRows(ps, nil, "", nil, map[string]bool{"greeter": true}, 40)[3:] {
		got, to = append(got, plain(r.text)), append(to, r.to)
	}
	if want := []string{"▾ Completed (2)", "  ✓ sing", "  – hum"}; !slices.Equal(got, want) {
		t.Errorf("the list is %q, not %q", got, want)
	}
	if want := []target{{completed: "greeter"}, {dir: "/g/changes/sing", doc: "06-landing.md"}, {dir: "/g/changes/hum", doc: "record.md"}}; !slices.Equal(to, want) {
		t.Errorf("the rows open %v, not %v", to, want)
	}
}

// The cursor goes from one row that opens something to the next, up and
// down, and stays at either end.
func TestTheCursorPassesOverRowsThatOpenNothing(t *testing.T) {
	t.Parallel()
	rows := []row{{to: target{made: true}}, {}, {to: target{dir: "a"}}, {}, {to: target{dir: "b"}}}
	if got := step(rows, 0, true); got != 2 {
		t.Errorf("down from the first, the cursor is on %d", got)
	}
	if got := step(rows, 2, false); got != 0 {
		t.Errorf("up from a, the cursor is on %d", got)
	}
	if got := step(rows, 4, true); got != 4 {
		t.Errorf("down from the last, the cursor is on %d", got)
	}
}
