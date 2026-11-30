package artifact

import (
	"os"
	"path/filepath"
	"testing"
)

// Two files of one name in two folders keep their prior states apart, and a
// change admitted when they were kept by name alone is still read.
func TestPriorStatesAreKeptByTheirWholePath(t *testing.T) {
	dir := t.TempDir()
	put := func(rel, content string) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put(BaselineOf("a/x_test.go")+".before", "in a\n")
	put(BaselineOf("b/x_test.go")+".absent", "")
	put("baseline/old.go.before", "by name\n")
	if b, existed, known := Prior(dir, "a/x_test.go"); string(b) != "in a\n" || !existed || !known {
		t.Errorf("a/x_test.go read as %q, %v, %v", b, existed, known)
	}
	if _, existed, known := Prior(dir, "b/x_test.go"); existed || !known {
		t.Errorf("b/x_test.go read as existed %v, known %v", existed, known)
	}
	if b, _, known := Prior(dir, "deep/old.go"); string(b) != "by name\n" || !known {
		t.Errorf("a prior state kept by name was not read: %q", b)
	}
	if _, _, known := Prior(dir, "c/none.go"); known {
		t.Error("a file never captured was taken as known")
	}
}
