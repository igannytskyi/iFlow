//go:build unix

package cli

import (
	"context"
	"os"
	"syscall"
	"time"
)

// renew runs this program again, with what it was given, once a later
// build is put in its place and has stood unchanged for a look, until ctx
// ends: a pane Rex keeps shows what the build that carries the tasks
// shows, and is never run from a build half written.
func renew(ctx context.Context, every time.Duration) {
	self, err := os.Executable()
	if err != nil {
		return
	}
	was, err := os.Stat(self)
	if err != nil {
		return
	}
	var standing time.Time
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		now, err := os.Stat(self)
		if err != nil || now.ModTime().Equal(was.ModTime()) {
			continue
		}
		if !now.ModTime().Equal(standing) {
			standing = now.ModTime() // changed since the last look: looked at again
			continue
		}
		_ = syscall.Exec(self, os.Args, os.Environ()) // returns only where it failed; the pane goes on as it is
		was = now
	}
}
