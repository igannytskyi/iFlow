// Package machine shares the machine a service runs on between the heavy
// commands its runs carry: an estate's test suite uses every core it is
// given, so that several at once on few cores each take many times as
// long, past every bound, where one after another each takes its own.
package machine

import (
	"context"
	"sync"

	"github.com/igannytskyi/iflow/internal/tuning"
)

var (
	mu    sync.Mutex
	slots = make(chan struct{}, tuning.Default().Service.Heavy)
)

// Share sets how many heavy commands run at once from here on — the
// person's bound, tuning.Service.Heavy; those that hold a share keep it.
func Share(n int) {
	mu.Lock()
	defer mu.Unlock()
	if n >= 1 && cap(slots) != n {
		slots = make(chan struct{}, n)
	}
}

// Hold waits for a share of the machine for one heavy command, and answers
// with what lets it go; it gives up when ctx ends. The time spent waiting is
// not the command's: its bound starts once it holds its share.
func Hold(ctx context.Context) (release func(), err error) {
	mu.Lock()
	s := slots
	mu.Unlock()
	select {
	case s <- struct{}{}:
		return func() { <-s }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
