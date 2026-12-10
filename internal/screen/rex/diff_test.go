package rex

import (
	"strings"
	"testing"

	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// A task's diff shows each file and its count of lines, then each file's
// diff: added green, taken away red, a hunk's head cyan.
func TestATasksDiffIsShownInColour(t *testing.T) {
	t.Parallel()
	got := diffed([]protocol.FileDiff{{Path: "greet.go", Added: 1, Removed: 1, Unified: "--- a/greet.go\n+++ b/greet.go\n@@ -1 +1 @@\n-hello\n+HELLO\n"}})
	for _, want := range []string{"1 file(s)", paint(green, "+1"), paint(cyan, "@@ -1 +1 @@"), paint(red, "-hello"), paint(green, "+HELLO"), paint(dim, "+++ b/greet.go")} {
		if !strings.Contains(got, want) {
			t.Errorf("the diff does not show %q:\n%s", want, got)
		}
	}
	if got := diffed(nil); !strings.Contains(got, "nothing is changed yet") {
		t.Errorf("no diff shows %q", got)
	}
}
