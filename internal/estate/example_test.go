package estate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The example handed beside new tests is the test that builds most on the
// helpers the tests there declare, whole with its comment — how a test in
// that folder sets up what it judges; a folder whose tests build on no
// helper has none, and the file being written is not its own example.
func TestTheExampleIsTheTestThatBuildsMostOnTheHelpers(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write := func(rel, src string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, rel)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("ui/fixture_test.go", `package ui

func holding(v int) *window { return &window{v} }

func draw(w *window) {}
`)
	write("ui/view_test.go", `package ui

import "testing"

func TestBare(t *testing.T) {
	if 1 != 1 {
		t.Fatal()
	}
}

// A held window is drawn.
func TestHeld(t *testing.T) {
	w := holding(4)
	draw(w)
}

func TestPipeline(t *testing.T) {
	draw(nil)
	start()
	waitAll()
}
`)
	write("ui/new_test.go", `package ui

import "testing"

func TestNew(t *testing.T) { draw(holding(1)); holding(2) }
`)
	write("bare/a_test.go", "package bare\n\nimport \"testing\"\n\nfunc TestA(t *testing.T) {}\n")
	r := Open(dir)
	got := r.TestExample([]string{"ui/new_test.go"}, 1000)
	if !strings.HasPrefix(got, "ui/view_test.go:\n// A held window is drawn.\nfunc TestHeld") || strings.Contains(got, "TestPipeline") {
		t.Errorf("the example is %q", got)
	}
	if got := r.TestExample([]string{"bare/b_test.go"}, 1000); got != "" {
		t.Errorf("a folder whose tests build on no helper has the example %q", got)
	}
}
