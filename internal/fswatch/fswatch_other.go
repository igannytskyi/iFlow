//go:build !darwin

package fswatch

type stream struct{}

func (w *Watcher) start() error { return ErrUnwatched }
func (w *Watcher) stop()        {}
