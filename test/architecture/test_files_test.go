package architecture

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every test of a package is in the file named after the file it tests, so
// that a test has one place; a test of the whole is under test/, and the
// module's root holds none.
func TestEveryTestFileNamesTheFileItTests(t *testing.T) {
	for _, root := range []string{"internal", "cmd", "config"} {
		err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && d.Name() == "testdata" {
				return filepath.SkipDir
			}
			if d.IsDir() || !strings.HasSuffix(p, "_test.go") {
				return nil
			}
			if _, err := os.Stat(strings.TrimSuffix(p, "_test.go") + ".go"); err != nil {
				t.Errorf("%s names no file of its package: its tests belong in the test file of the file that holds what they test", p)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	root, _ := filepath.Glob("*_test.go")
	for _, p := range root {
		t.Errorf("%s is a test at the module's root: a test of the whole lives under test/", p)
	}
}
