package harness

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/igannytskyi/iflow/internal/tuning"
)

func put(t *testing.T, dir, rel, body string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func gone(dir, rel string) bool {
	_, err := os.Stat(filepath.Join(dir, filepath.FromSlash(rel)))
	return os.IsNotExist(err)
}

// A unit whose work is to remove a file removes it: a one-shot answer
// deletes it with a line of its own, as it writes a file with a block.
func TestAOneshotAnswerDeletesAFile(t *testing.T) {
	t.Parallel()
	ws := t.TempDir()
	put(t, ws, "old_test.go", "package a\n")
	put(t, ws, "keep.go", "package a\n")
	var asked []string
	m := scripted{asked: &asked, answers: []string{"=== DELETE: old_test.go\n=== SUMMARY: removed the old tests"}}
	res, err := Oneshot{Model: m}.Run(context.Background(),
		Task{Workspace: ws, Goal: "remove old_test.go", Scope: []string{"old_test.go"}}, func(Event) {})
	if err != nil {
		t.Fatal(err)
	}
	if res.Terminal != Candidate || !gone(ws, "old_test.go") || gone(ws, "keep.go") {
		t.Fatalf("the run ended %+v; old_test.go gone: %v", res, gone(ws, "old_test.go"))
	}
}

// What a unit may not change it may not delete either.
func TestAOneshotAnswerDeletesNothingOutsideItsScope(t *testing.T) {
	t.Parallel()
	ws := t.TempDir()
	put(t, ws, "keep.go", "package a\n")
	var asked []string
	m := scripted{asked: &asked, answers: []string{"=== DELETE: keep.go\n=== SUMMARY: removed it", "=== DELETE: keep.go\n=== SUMMARY: removed it"}}
	_, err := Oneshot{Model: m}.Run(context.Background(),
		Task{Workspace: ws, Goal: "remove old_test.go", Scope: []string{"old_test.go"}}, func(Event) {})
	if err != nil {
		t.Fatal(err)
	}
	if gone(ws, "keep.go") {
		t.Fatal("a file outside the scope was deleted")
	}
}

// An agent deletes a file of its scope with a tool, and is told what is
// wrong when there is no such file or it is not its to delete.
func TestAnAgentDeletesAFileOfItsScope(t *testing.T) {
	t.Parallel()
	ws := t.TempDir()
	put(t, ws, "old_test.go", "package a\n")
	put(t, ws, "keep.go", "package a\n")
	w := &workspace{bounds: tuning.Default().Agent, dir: ws, scope: []string{"old_test.go"}, ctx: context.Background()}
	del, ok := lookup("delete_file")
	if !ok || !del.writes {
		t.Fatal("there is no delete_file tool that changes the workspace")
	}
	if _, err := del.run(w, map[string]string{"path": "old_test.go"}); err != nil || !gone(ws, "old_test.go") {
		t.Fatalf("old_test.go was not deleted: %v", err)
	}
	if _, err := del.run(w, map[string]string{"path": "old_test.go"}); err == nil {
		t.Error("a file that is not there was said deleted")
	}
	if _, err := del.run(w, map[string]string{"path": "keep.go"}); err == nil || gone(ws, "keep.go") {
		t.Error("a file outside the scope was deleted")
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
