package rex

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A document is drawn with its headings bold and the ids of objects in
// colour.
func TestADocumentIsDrawnWithItsHeadingsAndIds(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "01-specification.md")
	if err := os.WriteFile(file, []byte("# Specification\n- CR-001-01 shouts\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := document(file)
	for _, want := range []string{paint(bold+cyan, "Specification"), paint(yellow, "CR-001-01")} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is not in\n%q", want, got)
		}
	}
}
