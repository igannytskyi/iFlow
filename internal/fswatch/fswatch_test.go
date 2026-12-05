package fswatch

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// watched watches a fresh directory, telling each move on the channel.
func watched(t *testing.T, keep func(string) bool) (string, chan struct{}) {
	t.Helper()
	root := t.TempDir()
	moved := make(chan struct{}, 64)
	w, err := New(root, keep, func() {
		select {
		case moved <- struct{}{}:
		default:
		}
	})
	if errors.Is(err, ErrUnwatched) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	return root, moved
}

func write(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// told waits for the watcher to tell of a move, up to a deadline far past
// what the system takes.
func told(moved chan struct{}) bool {
	select {
	case <-moved:
		return true
	case <-time.After(10 * time.Second):
		return false
	}
}

// quiet says whether nothing is told in what the system takes to tell.
func quiet(moved chan struct{}) bool {
	select {
	case <-moved:
		return false
	case <-time.After(300 * time.Millisecond):
		return true
	}
}

func drain(moved chan struct{}) {
	for !quiet(moved) {
	}
}

// A file written under the root is told of.
func TestAFileWrittenIsToldOf(t *testing.T) {
	t.Parallel()
	root, moved := watched(t, nil)
	write(t, filepath.Join(root, "a", "b.go"), "package a")
	if !told(moved) {
		t.Error("a file written under the root was not told of")
	}
}

// What the caller does not keep is not told of; what it keeps is.
func TestWhatIsNotKeptIsNotToldOf(t *testing.T) {
	t.Parallel()
	root, moved := watched(t, func(rel string) bool { return !strings.HasPrefix(rel, ".estate/") && rel != ".estate" })
	write(t, filepath.Join(root, ".estate", "index.gob"), "derived")
	drain(moved) // the root's own creation may still be on its way
	write(t, filepath.Join(root, ".estate", "index.gob"), "derived again")
	if !quiet(moved) {
		t.Error("a write under .estate was told of")
	}
	write(t, filepath.Join(root, "kept.go"), "kept")
	if !told(moved) {
		t.Error("a kept write was not told of")
	}
}
