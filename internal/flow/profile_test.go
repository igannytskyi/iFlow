package flow

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// The estate's own runner, where it keeps one, runs the tests; its language
// still gives an agent its build and its check of one file.
func TestARunnerTheEstateKeepsAndItsLanguage(t *testing.T) {
	t.Parallel()
	repo := t.TempDir()
	for f, s := range map[string]string{"go.mod": "module m\n", "test.sh": "#!/bin/sh\n"} {
		if err := os.WriteFile(filepath.Join(repo, f), []byte(s), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	p, ok := detect(repo)
	if !ok || p.Name != "test.sh" || p.Format == nil || len(p.Build) == 0 {
		t.Fatalf("a Go estate with its own runner lost its language: %+v", p)
	}
	if got := p.Named([]string{"TestA", "greet (names)"}, repo); !slices.Equal(got, []string{"test.sh", "TestA", `greet \(names\)`}) {
		t.Errorf("the runner was asked %q", got)
	}
}
