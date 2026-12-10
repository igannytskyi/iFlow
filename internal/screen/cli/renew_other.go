//go:build !unix

package cli

import (
	"context"
	"time"
)

// renew does nothing where a program cannot be run again in its place:
// the pane goes on as the build it began with.
func renew(context.Context, time.Duration) {}
