package ui

import (
	"image"
	"path/filepath"
	"slices"
	"testing"

	"gioui.org/layout"
	"gioui.org/op"

	"github.com/igannytskyi/iflow/internal/method/gate"
	"github.com/igannytskyi/iflow/internal/method/meta"
	"github.com/igannytskyi/iflow/internal/service"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// Each line of a diff knows where it is: an added or kept line by its
// number in the file the change leaves, a removed one by its number
// before; a hunk's heading has no place.
func TestADiffsLinesKnowWhereTheyAre(t *testing.T) {
	unified := "--- a/greet.go\n+++ b/greet.go\n@@ -3,4 +3,5 @@ func Greet\n keep\n-old\n+new\n+more\n keep too\n\\ No newline at end of file\n"
	type at struct {
		line    int
		removed bool
		text    string
	}
	var got []at
	for _, l := range diffLines("greet.go", unified) {
		if l.Path != "greet.go" {
			t.Errorf("a line of greet.go is placed in %q", l.Path)
		}
		got = append(got, at{l.Line, l.Removed, l.Text})
	}
	want := []at{{0, false, "@@ -3,4 +3,5 @@ func Greet"}, {3, false, " keep"}, {4, true, "-old"}, {4, false, "+new"},
		{5, false, "+more"}, {6, false, " keep too"}, {0, false, `\ No newline at end of file`}}
	if !slices.Equal(got, want) {
		t.Errorf("the lines are placed\n%v\nwant\n%v", got, want)
	}
}

// While the person judges a finished change, its lines take notes, and
// sending it back sends them with what was said, once; on a change not
// waiting to be judged, no line takes a note.
func TestNotesOnTheLinesGoBackWithTheChange(t *testing.T) {
	u := testUI(t, nil, filepath.Join(gate.Home(), "examples", "greeting"), t.TempDir())
	p, c := candidateChange(t, u)
	layoutDiff := func() {
		var ops op.Ops
		gtx := layout.Context{Ops: &ops, Constraints: layout.Exact(image.Pt(1200, 4000))}
		files := []protocol.FileDiff{{Path: "greet.go", Added: 1, Removed: 1,
			Unified: "--- a/greet.go\n+++ b/greet.go\n@@ -4 +4 @@\n-\treturn name\n+\treturn strings.TrimSpace(name)\n"}}
		column(0, u.filesDiff(p, c, files)...)(gtx)
	}
	layoutDiff()
	if n := controls(u, "note/"); len(n) > 0 {
		t.Fatalf("lines of a change nobody waits on take notes: %v", n)
	}

	v := service.State{Statement: "trim the name", Dir: c.Change.Dir, Question: "Does the change do what only you can judge?"}
	for i := 1; i <= 4; i++ {
		v.Areas[i] = protocol.Done
	}
	v.Areas[5] = protocol.Waiting
	h := holding(p, v)
	layoutDiff()
	if len(controls(u, "note/")) == 0 {
		t.Fatal("no line of the change the person judges takes a note")
	}

	note := meta.LineNote{Path: "greet.go", Line: 4, Text: "+\treturn strings.TrimSpace(name)", Note: "trim only spaces"}
	p.notes = map[string][]meta.LineNote{c.Change.Dir: {note}}
	u.sendBack(p, "")
	if len(h.refused) != 1 || h.refused[0] != meta.WithNotes("", []meta.LineNote{note}) {
		t.Fatalf("sent back %q, want the note alone", h.refused)
	}
	if len(p.notes[c.Change.Dir]) != 0 {
		t.Error("the notes sent back are kept, to be sent again")
	}
	u.sendBack(p, "")
	if len(h.refused) != 1 {
		t.Error("nothing said and no note, and still the change was sent back")
	}
}
