package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/igannytskyi/iflow/internal/screen/rex"
)

// Rex shows the tasks at work in Rex: iflow rex [project | change]. The
// project — the folder it is started in where none is named — is a Rex
// session, each change a run carries now a tab of it, and in the tab a
// pane for each who of the change's console — a unit's agent, an area —
// following what its commands say as they say it. A change named is shown
// until no run carries it. It reads the folders where it runs: the
// service's machine.
func (app *App) Rex(ctx context.Context, args []string) int {
	if len(args) > 1 {
		fmt.Fprintln(app.Out, "usage: iflow rex [project | change]")
		return Misused
	}
	where, err := os.Getwd()
	if len(args) == 1 {
		where, err = filepath.Abs(args[0])
	}
	if err != nil {
		return app.fatal(err)
	}
	if _, err := os.Stat(where); err != nil {
		return app.fatal(err)
	}
	r, err := rex.Find(os.Getenv)
	if err != nil {
		return app.fatal(err)
	}
	err = r.Follow(ctx, where, app.bounds().Screen.Filled().Looked.D(), func(change, who string) {
		fmt.Fprintf(app.Out, "  %s: %s is shown in its pane\n", change, who)
	})
	if err != nil {
		return app.fatal(err)
	}
	return OK
}
