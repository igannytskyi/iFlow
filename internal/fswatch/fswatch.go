// Package fswatch tells, from the file system's own notifications, when
// something under a directory has moved: a screen learns of it in about ten
// milliseconds without looking at any file. The notifications come after
// the writes they tell of, not with them, so they are for showing what
// moved, never for vouching that nothing did: what judges looks at the
// files. Where the system gives no notifications, New says so, and the
// caller looks for itself.
package fswatch

import (
	"errors"
	"path/filepath"
	"strings"
)

// ErrUnwatched is New's answer where this system gives no notifications.
var ErrUnwatched = errors.New("this system gives no notifications of files moving")

// Watcher tells of what moves under one directory.
type Watcher struct {
	root    string
	keep    func(rel string) bool
	changed func()
	stream  stream
}

// New watches root, calling changed — on a goroutine of its own, one call
// at a time — whenever a path under it moves for which keep holds, by its
// path relative to root with forward slashes; a nil keep keeps every path.
// changed is called too where the system says it lost track, since then
// anything may have moved.
func New(root string, keep func(rel string) bool, changed func()) (*Watcher, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	w := &Watcher{root: abs, keep: keep, changed: changed}
	if err := w.start(); err != nil {
		return nil, err
	}
	return w, nil
}

// Close stops watching; changed is not called once it returns. It waits
// for a call of changed under way, so changed must not call it.
func (w *Watcher) Close() error {
	w.stop()
	return nil
}

// kept says whether the system's path is one the caller keeps.
func (w *Watcher) kept(path string) bool {
	rel, err := filepath.Rel(w.root, path)
	if err != nil || strings.HasPrefix(rel, "..") {
		return false
	}
	rel = filepath.ToSlash(rel)
	return rel == "." || w.keep == nil || w.keep(rel)
}
