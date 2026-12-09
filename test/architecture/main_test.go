package architecture

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/igannytskyi/iflow/internal/method/gate"
)

// TestMain runs every test here from the module's root, where the tree it
// reads lies: this directory holds the tests and nothing they read.
func TestMain(m *testing.M) {
	if err := os.Chdir(filepath.Join("..", "..")); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

const module = gate.Module

// sources is every Go file of the program that is not a test's, nor data a
// test reads.
func sources(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, p := range goFiles(t) {
		if !strings.HasSuffix(p, "_test.go") {
			out = append(out, p)
		}
	}
	return out
}

// goFiles is every Go file of the module that is its own: the program's,
// its configuration's and its tests', and no data a test reads.
func goFiles(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, root := range []string{"internal", "cmd", "config", "test"} {
		err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && d.Name() == "testdata" {
				return filepath.SkipDir
			}
			if !d.IsDir() && strings.HasSuffix(p, ".go") {
				out = append(out, p)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return out
}
