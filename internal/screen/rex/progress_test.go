package rex

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/igannytskyi/iflow/internal/console"
)

// The progress pane shows the who that said something last until one is
// clicked on its top row, follows the latest again once that one is
// clicked again, goes from one who to the next by [ and ], and scrolls
// back by the wheel and to the foot by G.
func TestProgressShowsTheLatestWhoUntilOneIsChosen(t *testing.T) {
	t.Parallel()
	box := t.TempDir()
	write := func(who, text string) {
		t.Helper()
		f, err := os.OpenFile(filepath.Join(box, console.Name(who)), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := f.WriteString(text); err != nil {
			t.Fatal(err)
		}
	}
	p := &progress{box: box, heard: map[string]*heard{}}
	if !strings.Contains(p.draw(80, 10), "nothing has run yet") {
		t.Error("a pane with nothing run says nothing of it")
	}
	write("WU-001-01", "$ go test ./...\n")
	p.look()
	write("5 assurance", "— passed in 1s\n")
	p.look()
	if p.shown() != "5 assurance" {
		t.Fatalf("the pane shows %q, not the latest", p.shown())
	}
	p.draw(80, 10)
	i := slices.IndexFunc(p.spans, func(s [3]int) bool { return p.whos[s[2]] == "WU-001-01" })
	if i < 0 {
		t.Fatalf("the top row names %v", p.whos)
	}
	unit := p.spans[i]
	p.do(click{row: 0, col: unit[0]})
	write("5 assurance", "— passed again\n")
	p.look()
	if p.shown() != "WU-001-01" || !strings.Contains(plain(p.draw(80, 10)), "$ go test ./...") {
		t.Errorf("the who clicked is not the one shown: %q", p.shown())
	}
	p.do(click{row: 0, col: unit[0]})
	if p.shown() != "5 assurance" {
		t.Errorf("clicked again, the pane shows %q, not the latest", p.shown())
	}
	p.do(click{row: -1, key: ']'})
	if p.shown() != "WU-001-01" {
		t.Errorf("] from 5 assurance goes to %q", p.shown())
	}
	for i := range 20 {
		write("WU-001-01", "line "+strings.Repeat("x", i)+"\n")
	}
	p.look()
	p.draw(80, 5)
	p.do(click{row: -1, wheel: -wheelRows})
	if p.back != wheelRows || !strings.Contains(p.draw(80, 5), "↑ G") {
		t.Errorf("scrolled back %d rows", p.back)
	}
	p.do(click{row: -1, key: 'G'})
	if p.back != 0 {
		t.Errorf("G leaves the pane %d rows back", p.back)
	}
}
