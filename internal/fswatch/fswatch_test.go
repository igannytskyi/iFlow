package fswatch

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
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

// Nothing is told once Close returns, however much is moving while it is
// called: a call under way is waited out, and none is begun after.
func TestNothingIsToldAfterClose(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	stop := make(chan struct{})
	writing := make(chan struct{})
	go func() {
		defer close(writing)
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			_ = os.WriteFile(filepath.Join(root, "f"+strings.Repeat("x", i%8)), []byte{byte(i)}, 0o644)
		}
	}()
	defer func() { close(stop); <-writing }()
	for range 30 {
		var mu sync.Mutex
		closed := false
		w, err := New(root, nil, func() {
			mu.Lock()
			defer mu.Unlock()
			if closed {
				t.Error("told of a move after Close returned")
			}
		})
		if errors.Is(err, ErrUnwatched) {
			t.Skip(err)
		}
		if err != nil {
			t.Fatal(err)
		}
		w.Close()
		mu.Lock()
		closed = true
		mu.Unlock()
	}
}
