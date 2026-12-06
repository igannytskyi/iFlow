//go:build nowindow

package cli

import (
	"context"
	"errors"
)

// Desk is not in a build made without the window (-tags nowindow), as the
// server's is: its screens are elsewhere, and speak to it over the protocol.
func (app *App) Desk(context.Context, []string) int {
	return app.fatal(errors.New("this build has no window (built with -tags nowindow); open it on the machine you sit at"))
}
