package flow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/igannytskyi/iflow/internal/estate"
	"github.com/igannytskyi/iflow/internal/tuning"
)

// A unit whose files do not fit what one agent is handed goes back to its
// planner, to be divided; a unit of one file too long for it cannot be
// divided, and its agent reads that file by parts.
func TestAUnitTooLargeForOneAgentIsSentBack(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	long := "package greet\n\n" + strings.Repeat("// a line of the long file, to give it weight\n", 200)
	for _, f := range []string{"a.go", "b.go"} {
		if err := os.WriteFile(filepath.Join(repo, f), []byte(long), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r := &Run{repo: repo, dir: t.TempDir(), cfg: Config{Estate: estate.NewLocal(), Bounds: tuning.Set{Flow: tuning.Flow{PackTokens: 3000}}}}
	if why := r.oversized(unit{scope: []string{"a.go", "b.go"}}); !strings.Contains(why, "divide it") {
		t.Errorf("a unit changing two files over the budget was let be: %q", why)
	}
	if why := r.oversized(unit{scope: []string{"greet.go"}, reads: []string{"a.go", "b.go"}}); why != "" {
		t.Errorf("a unit was sent back for what it only reads, which is outlined where it does not fit: %q", why)
	}
	if why := r.oversized(unit{scope: []string{"a.go"}}); why != "" {
		t.Errorf("a unit of one file was sent back, though no plan can divide it: %q", why)
	}
	if why := r.oversized(unit{scope: []string{"greet.go"}, reads: []string{"greet_test.go"}}); why != "" {
		t.Errorf("a small unit was sent back: %q", why)
	}
}

// What a unit reads exists, or a unit before it writes it: a file only a
// later unit will write is not there to read, and the plan goes back to its
// planner to mend.
func TestWhatAUnitMayRead(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	r := &Run{repo: repo, dir: t.TempDir(), cfg: Config{Estate: estate.NewLocal()}, changed: func() {}}
	plan := func(reads string, first bool) planDraft {
		var p planDraft
		reader := `{"title":"reader","scope":["shout_test.go"],"criteria":["CR-001-01"],"objective":"o","tasks":["t"],"reads":["` + reads + `"]}`
		writer := `{"title":"writer","scope":["greet.go","loud.go"],"criteria":["CR-001-01"],"objective":"o","tasks":["t"]}`
		js := `{"units":[` + reader + `,` + writer + `]}`
		if !first {
			js = `{"units":[` + writer + `,` + reader + `]}`
		}
		if err := json.Unmarshal([]byte(js), &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if _, why := r.unitsOf(plan("greet.go", true)); why != "" {
		t.Errorf("a unit reading a file that exists was not let read it: %s", why)
	}
	if _, why := r.unitsOf(plan("loud.go", true)); !strings.Contains(why, "neither exists nor is written before it") {
		t.Errorf("a unit reading what only a later unit writes was let be: %q", why)
	}
	if _, why := r.unitsOf(plan("loud.go", false)); why != "" {
		t.Errorf("a unit reading what an earlier unit writes was not let read it: %s", why)
	}
}
