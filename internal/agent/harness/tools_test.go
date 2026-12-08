package harness

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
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

// What an agent blames is what the framework can act on: a test it must
// pass, by name; a file of the repository, by its path. Anything else is
// refused, to be said again — never guessed at.
func TestCannotBlamesOnlyWhatIsThere(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "internal", "ui"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "internal", "ui", "remote.go"), []byte("package ui\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ws := &workspace{bounds: tuning.Default().Agent, dir: dir, tests: []string{"TestFeed", "TestStrip"}}
	tool, _ := lookup("cannot")
	_, err := tool.run(ws, map[string]string{"why": "the hook lives in remote.go", "tests": "TestFeed", "files": "./internal/ui/remote.go"})
	var b Blocked
	if !errors.As(err, &b) || len(b.Tests) != 1 || b.Tests[0] != "TestFeed" || len(b.Files) != 1 || b.Files[0] != "internal/ui/remote.go" {
		t.Fatalf("what was blamed rightly was not taken: %v", err)
	}
	for _, args := range []map[string]string{
		{"why": "w", "tests": "TestNowhere"},
		{"why": "w", "files": "remote.go"},
		{"why": "w", "files": "/etc/passwd"},
	} {
		if _, err := tool.run(ws, args); !errors.As(err, new(errRefused)) {
			t.Errorf("%v was taken: %v", args, err)
		}
	}
}

// An agent that writes a file outside its unit's scope is given it where
// the task can widen it, and that is said; refused, it is told why.
func TestAFileBeyondTheUnitIsGivenOrRefusedWithWhy(t *testing.T) {
	dir := t.TempDir()
	ws := &workspace{bounds: tuning.Default().Agent, dir: dir, scope: []string{"feed.go"}, widen: func(p string) string {
		if p == "remote.go" {
			return ""
		}
		return "WU-3 writes it, carried apart from this unit"
	}}
	tool, _ := lookup("write_file")
	if _, err := tool.run(ws, map[string]string{"path": "remote.go", "content": "package ui\n"}); err != nil {
		t.Fatalf("a file the task could give was refused: %v", err)
	}
	if len(ws.widened) != 1 || ws.widened[0] != "remote.go" || !ws.writable("remote.go") {
		t.Errorf("the file given is not said: %v", ws.widened)
	}
	_, err := tool.run(ws, map[string]string{"path": "app.go", "content": "package ui\n"})
	if err == nil || !strings.Contains(err.Error(), "WU-3 writes it") {
		t.Errorf("a file the task could not give was written, or refused without why: %v", err)
	}
}
