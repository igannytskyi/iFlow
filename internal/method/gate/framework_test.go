package gate

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// The framework is known by its module, not by where its packages lie: this
// repository is one, an estate of another module is not, and neither is a
// folder with no go.mod.
func TestTheFrameworkIsKnownByItsModule(t *testing.T) {
	t.Parallel()
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Join(filepath.Dir(file), "..", "..", "..")
	if !IsFramework(root) {
		t.Errorf("IsFramework(%q) = false, want true: it is this repository", root)
	}
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, "go.mod"), []byte("module example.com/greet\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if IsFramework(other) {
		t.Errorf("IsFramework(%q) = true for another module", other)
	}
	if IsFramework(t.TempDir()) {
		t.Error("IsFramework = true for a folder with no go.mod")
	}
}
