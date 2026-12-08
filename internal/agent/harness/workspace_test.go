package harness

import (
	"os"
	"path/filepath"
	"slices"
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
