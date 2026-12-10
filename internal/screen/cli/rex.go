package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/igannytskyi/iflow/internal/screen/rex"
	"github.com/igannytskyi/iflow/internal/service"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// Rex shows the service's tasks in Rex: iflow rex [project | change].
// Each project is a Rex session, each of its tasks still open — carried
// now, or stopped — a tab of it, made as tasks begin: every project's,
// where none is named; one project's, or one change's alone. A tab holds
// the task's own pane — its path, how it stands, its questions answered
// there — and a pane for each who of the change's console, a unit's agent
// or an area, following what its commands say as they say it. It asks the
// service of this machine, whose folders it reads, until it is stopped.
//
// What Rex's own actions run: iflow rex --status <change> is a task's own
// pane; --projects lists the service's projects, one JSON object a line;
// --start <project> <task> starts a task in the service and returns, its
// tab opened by the iflow rex that follows the project.
func (app *App) Rex(ctx context.Context, args []string) int {
	const usage = "usage: iflow rex [project | change]\n       iflow rex --status <change> | --projects | --start <project> <task>"
	switch {
	case len(args) == 2 && args[0] == "--status":
		return app.rexStatus(ctx, args[1])
	case len(args) == 1 && args[0] == "--projects":
		return app.rexProjects(ctx)
	case len(args) >= 3 && args[0] == "--start":
		return app.rexStart(ctx, args[1], strings.Join(args[2:], " "))
	case len(args) > 1 || (len(args) == 1 && strings.HasPrefix(args[0], "--")):
		fmt.Fprintln(app.Out, usage)
		return Misused
	}
	where := ""
	if len(args) == 1 {
		abs, err := filepath.Abs(args[0])
		if err != nil {
			return app.fatal(err)
		}
		where = abs
	}
	r, err := rex.Find(os.Getenv)
	if err != nil {
		return app.fatal(err)
	}
	iflow, err := os.Executable()
	if err != nil {
		return app.fatal(err)
	}
	c, err := app.here(ctx)
	if err != nil {
		return app.fatal(err)
	}
	defer c.Close()
	shown := func(ctx context.Context) ([]rex.Shown, error) {
		var also []string
		if where != "" {
			also = append(also, where)
		}
		ps, err := c.Projects(ctx, also...)
		if err != nil {
			return nil, err
		}
		s, ok := rex.Open(ps, where)
		if !ok {
			return nil, fmt.Errorf("%s is no project of the service's, nor a change of one", where)
		}
		return s, nil
	}
	err = r.Follow(ctx, iflow, shown, app.bounds().Screen.Filled().Looked.D(), func(change, who string) {
		fmt.Fprintf(app.Out, "  %s: %s is shown in its pane\n", change, who)
	})
	if err != nil {
		return app.fatal(err)
	}
	return OK
}

// here is the service of this machine: the one whose folders Rex's panes
// here follow, wherever else this machine's screens are pointed. None is
// started for it.
func (app *App) here(ctx context.Context) (*service.Client, error) {
	c, err := service.Dial(ctx, protocol.Socket(), "iflow rex", nil)
	if err != nil {
		return nil, fmt.Errorf("no service runs on this machine: %w", err)
	}
	return c, nil
}

// rexProjects lists the service's projects, one JSON object a line: what
// Rex's action to start a task offers to choose from.
func (app *App) rexProjects(ctx context.Context) int {
	c, err := app.here(ctx)
	if err != nil {
		return app.fatal(err)
	}
	defer c.Close()
	ps, err := c.Projects(ctx)
	if err != nil {
		return app.fatal(err)
	}
	enc := json.NewEncoder(app.Out)
	for _, p := range ps {
		if err := enc.Encode(struct {
			Path string `json:"path"`
			Name string `json:"name"`
		}{p.Path, p.Name}); err != nil {
			return app.fatal(err)
		}
	}
	return OK
}

// rexStart starts task on project in the service, and returns: the run
// goes on there, and the iflow rex that follows the project shows it.
func (app *App) rexStart(ctx context.Context, project, task string) int {
	c, err := app.here(ctx)
	if err != nil {
		return app.fatal(err)
	}
	defer c.Close()
	if _, err := c.Start(ctx, protocol.StartParams{Project: project, Statement: task}); err != nil {
		return app.fatal(err)
	}
	fmt.Fprintf(app.Out, "  started on %s: %s\n", filepath.Base(project), task)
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
