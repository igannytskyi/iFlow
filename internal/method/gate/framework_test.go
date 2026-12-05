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

// What the gate reads of its own source, and the package it builds with a
// rule broken, are where the module keeps them.
func TestTheGatesOwnPackagesAreWhereItLooks(t *testing.T) {
	t.Parallel()
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Join(filepath.Dir(file), "..", "..", "..")
	for _, pkg := range []string{gatePackage, ledgerPackage} {
		files, _ := filepath.Glob(filepath.Join(root, packageDir(pkg), "*.go"))
		if len(files) == 0 {
			t.Errorf("no source of %s at %s", pkg, packageDir(pkg))
		}
	}
	if got, want := filepath.Dir(file), filepath.Join(root, packageDir(gatePackage)); filepath.Clean(got) != filepath.Clean(want) {
		t.Errorf("packageDir(%q) = %q, but the gate lies at %q", gatePackage, want, got)
	}
}
