package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/igannytskyi/iflow/internal/screen/rex"
	"github.com/igannytskyi/iflow/internal/service"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// Rex shows the tasks at work in Rex: iflow rex [project | change]. The
// project — the folder it is started in where none is named — is a Rex
// session, each change a run carries now a tab of it, and in the tab a
// pane for each who of the change's console — a unit's agent, an area —
// following what its commands say as they say it. A change named is shown
// until no run carries it. It reads the folders where it runs: the
// service's machine. iflow rex --status <change> is a task's own pane:
// its path step by step, how it stands told to Rex, its questions
// answered there.
func (app *App) Rex(ctx context.Context, args []string) int {
	if len(args) == 2 && args[0] == "--status" {
		return app.rexStatus(ctx, args[1])
	}
	if len(args) > 1 {
		fmt.Fprintln(app.Out, "usage: iflow rex [project | change]\n       iflow rex --status <change>")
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
	iflow, err := os.Executable()
	if err != nil {
		return app.fatal(err)
	}
	err = r.Follow(ctx, iflow, where, app.bounds().Screen.Filled().Looked.D(), func(change, who string) {
		fmt.Fprintf(app.Out, "  %s: %s is shown in its pane\n", change, who)
	})
	if err != nil {
		return app.fatal(err)
	}
	return OK
}

// rexStatus is a task's own pane in Rex: the change in dir, through the
// service of this machine — the one whose folders the panes beside it
// follow, wherever else this machine's screens are pointed — until the
// pane is closed. None is started for it: where none runs, no run carries
// the change.
func (app *App) rexStatus(ctx context.Context, dir string) int {
	moved := make(chan string, 1)
	c, err := service.Dial(ctx, protocol.Socket(), "iflow rex", func(run string) {
		select {
		case moved <- run:
		default:
		}
	})
	if err != nil {
		fmt.Fprintf(app.Out, "  no service runs on this machine, so no run carries %s: %v\n", dir, err)
		<-ctx.Done()
		return OK
	}
	defer c.Close()
	if err := rex.Status(ctx, c, moved, dir, app.Out, os.Stdin); err != nil {
		return app.fatal(err)
	}
	return OK
}
