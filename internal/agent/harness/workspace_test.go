package harness

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A copy of the estate leaves out the estate's own changes — what will
// judge the work — and keeps a changes folder deeper down, which is part of
// the estate its tests read.
func TestASnapshotKeepsAnExamplesChanges(t *testing.T) {
	root := t.TempDir()
	for _, p := range []string{"changes/c/01-specification.md", "examples/e/changes/x/record.md", "a.go"} {
		full := filepath.Join(root, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ws, err := Snapshot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(ws)
	if _, err := os.Stat(filepath.Join(ws, "changes")); err == nil {
		t.Error("the estate's own changes were copied to where an agent works")
	}
	if _, err := os.Stat(filepath.Join(ws, "examples/e/changes/x/record.md")); err != nil {
		t.Error("an example's changes, which the estate's tests read, were left out")
	}
}

// A deletion a candidate made is carried with it: a unit built on it and
// the landing that enters it see the file gone, and the listing Keep
// writes is no file of the estate.
func TestADeletionIsCarriedWhereTheCandidateIsLaid(t *testing.T) {
	t.Parallel()
	estate, store := t.TempDir(), t.TempDir()
	put(t, estate, "old_test.go", "package a\n")
	put(t, estate, "a.go", "package a\n")
	ws, err := Snapshot(estate)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(ws)
	before, err := Manifest(ws)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(ws, "old_test.go")); err != nil {
		t.Fatal(err)
	}
	put(t, ws, "a.go", "package a // changed\n")
	changes, err := Since(ws, before)
	if err != nil {
		t.Fatal(err)
	}
	if err := Keep(ws, changes, store); err != nil {
		t.Fatal(err)
	}

	next, err := Snapshot(estate, store)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(next)
	if !gone(next, "old_test.go") || !gone(next, listingName) {
		t.Errorf("laid on a copy: old_test.go gone %v, the listing absent %v", gone(next, "old_test.go"), gone(next, listingName))
	}

	touched, err := Overlay(store, estate)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(touched)
	if !slices.Equal(touched, []string{"a.go", "old_test.go"}) || !gone(estate, "old_test.go") || !gone(estate, listingName) {
		t.Errorf("entered: touched %v, old_test.go gone %v, the listing absent %v", touched, gone(estate, "old_test.go"), gone(estate, listingName))
	}
}

// A copy made a repository of the estate's history reads as the estate
// does — its top, its commit, and what lies changed over it — and the
// estate is left as it was; a copy of an estate under no version control
// stays without one.
func TestAVersionedCopyReadsAsTheEstateDoes(t *testing.T) {
	estate := t.TempDir()
	git := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@a", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@a")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git(estate, "init", "--quiet")
	if err := os.WriteFile(filepath.Join(estate, "a.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(estate, "add", ".")
	git(estate, "commit", "--quiet", "-m", "first")
	head := git(estate, "rev-parse", "HEAD")
	ws, err := Snapshot(estate)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(ws)
	if err := os.WriteFile(filepath.Join(ws, "a.go"), []byte("package a\n\nvar X = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Versioned(context.Background(), estate, ws); err != nil {
		t.Fatal(err)
	}
	if top, _ := filepath.EvalSymlinks(git(ws, "rev-parse", "--show-toplevel")); top != ws {
		t.Errorf("the copy's top is %s, want itself", top)
	}
	if got := git(ws, "rev-parse", "HEAD"); got != head {
		t.Errorf("the copy stands on %s, want the estate's %s", got, head)
	}
	if st := git(ws, "status", "--porcelain"); st != "M a.go" {
		t.Errorf("the copy shows %q changed over the estate's commit, want a.go", st)
	}
	if st := git(estate, "status", "--porcelain"); st != "" {
		t.Errorf("the estate was changed: %q", st)
	}
	if wt := git(estate, "worktree", "list", "--porcelain"); strings.Count(wt, "worktree ") != 1 {
		t.Errorf("the estate holds more than its own worktree: %s", wt)
	}

	plain := t.TempDir()
	bare, err := Snapshot(plain)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(bare)
	if err := Versioned(context.Background(), plain, bare); err != nil {
		t.Errorf("an estate under no version control: %v", err)
	}
	if _, err := os.Stat(filepath.Join(bare, ".git")); err == nil {
		t.Error("a copy of an estate under no version control was made a repository")
	}
}
