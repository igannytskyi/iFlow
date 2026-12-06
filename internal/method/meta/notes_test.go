package meta

import "testing"

func TestNotesFollowWhatWasSaid(t *testing.T) {
	notes := []LineNote{
		{Path: "greet.go", Line: 12, Text: "\treturn name", Note: "trim it first"},
		{Path: "greet.go", Line: 7, Removed: true, Text: "// old", Note: "keep this comment"},
	}
	for said, want := range map[string]string{
		"not yet": "not yet\n\nOn the lines of the change:\n- greet.go:12 `return name`: trim it first\n- greet.go:7 (a line the change removed) `// old`: keep this comment",
		"  ":      "On the lines of the change:\n- greet.go:12 `return name`: trim it first\n- greet.go:7 (a line the change removed) `// old`: keep this comment",
	} {
		if got := WithNotes(said, notes); got != want {
			t.Errorf("WithNotes(%q) =\n%s\nwant\n%s", said, got, want)
		}
	}
	if got := WithNotes("as it was", nil); got != "as it was" {
		t.Errorf("with no note, what was said changed: %q", got)
	}
}
