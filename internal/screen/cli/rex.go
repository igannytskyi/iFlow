package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/igannytskyi/iflow/internal/screen/rex"
	"github.com/igannytskyi/iflow/internal/service"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// Rex carries the service's tasks in Rex: iflow rex [project | change]
// opens each task still open — carried now, or stopped — as a Rex session
// of its own, every project's where none is named, and goes on opening
// them as tasks begin and as their whos begin to work, until it is
// stopped. It asks the service of this machine, whose folders its panes
// read.
//
// What Rex runs: --pane <kind> <change | console file> [what] is one pane
// of a task — an area's, by its number; a document, by its file; an act's
// words, by the act; --projects lists the service's projects, one JSON object a line;
// --start <project> <task> starts a task and opens its session, saying
// its id; --act <act> <session> [text] does to a session's task what its
// chat would.
func (app *App) Rex(ctx context.Context, args []string) int {
	const usage = "usage: iflow rex [project | change]\n       iflow rex --pane <kind> <change> [what] | --projects | --start <project> <task> | --act <act> <session> [text]"
	switch {
	case (len(args) == 3 || len(args) == 4) && args[0] == "--pane":
		return app.rexPane(ctx, args[1], args[2], strings.Join(args[3:], ""))
	case len(args) == 1 && args[0] == "--projects":
		return app.rexProjects(ctx)
	case len(args) >= 3 && args[0] == "--start":
		return app.rexStart(ctx, args[1], strings.Join(args[2:], " "))
	case len(args) >= 3 && args[0] == "--act" && slices.Contains(rex.Acts, args[1]):
		return app.rexAct(ctx, args[1], args[2], strings.Join(args[3:], " "))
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
	r, iflow, err := app.rexes()
	if err != nil {
		return app.fatal(err)
	}
	c, err := app.here(ctx, nil)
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
	err = r.Follow(ctx, iflow, lazygit(), shown, app.bounds().Screen.Filled().Looked.D(), func(change, tab string) {
		fmt.Fprintf(app.Out, "  %s: %s is opened\n", change, tab)
	})
	if err != nil {
		return app.fatal(err)
	}
	return OK
}

// rexes is the rex program, and this one, which Rex's panes run.
func (app *App) rexes() (rex.CLI, string, error) {
	r, err := rex.Find(os.Getenv)
	if err != nil {
		return r, "", err
	}
	iflow, err := os.Executable()
	return r, iflow, err
}

// lazygit is the lazygit program, where there is one: a task's git tab.
func lazygit() string {
	p, err := exec.LookPath("lazygit")
	if err != nil {
		return ""
	}
	return p
}

// here is the service of this machine: the one whose folders Rex's panes
// here read, wherever else this machine's screens are pointed. None is
// started for it. moved, where given, is told each move of what is
// watched.
func (app *App) here(ctx context.Context, moved chan string) (*service.Client, error) {
	var tell func(string)
	if moved != nil {
		tell = func(what string) {
			select {
			case moved <- what:
			default:
			}
		}
	}
	c, err := service.Dial(ctx, protocol.Socket(), "iflow rex", tell)
	if err != nil {
		return nil, fmt.Errorf("no service runs on this machine: %w", err)
	}
	return c, nil
}

// rexPane is one pane of a task, of kind, showing the change in dir —
// or, for a who, its console file — and what of it: an area's number, a
// document's file, an act; until it is stopped, run again from a later
// build of iflow as soon as one is put in its place.
func (app *App) rexPane(ctx context.Context, kind, dir, what string) int {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	bounds := app.bounds().Screen.Filled().Rex
	go renew(ctx, bounds.Renew.D())
	r, iflow, err := app.rexes()
	if err != nil {
		return app.fatal(err)
	}
	h := rex.Here{CLI: r, Block: os.Getenv("REX_BLOCK"), Iflow: iflow}
	if h.Block != "" && kind != rex.PaneWho {
		if h.Session, err = r.Holding(ctx, h.Block); err != nil {
			return app.fatal(err)
		}
	}
	t := rex.Term{In: os.Stdin, Out: app.Out}
	if kind == rex.PaneWho {
		err = rex.Who(ctx, dir, bounds.Read.D(), app.Out)
	} else if kind == rex.PaneDoc {
		err = rex.Doc(ctx, h, dir, what, bounds.Look.D(), t)
	} else {
		err = app.served(ctx, kind, dir, what, h, &t)
	}
	if err != nil {
		return app.fatal(err)
	}
	return OK
}

// served is a pane of kind that the service feeds, begun again each time
// the service is, so that the pane, and its tab, outlive the service's
// restarts; it ends when the pane does of itself — Ctrl-C, a floating
// pane done.
func (app *App) served(ctx context.Context, kind, dir, what string, h rex.Here, t *rex.Term) error {
	look := app.bounds().Screen.Filled().Rex.Look.D()
	var typed <-chan string
	if kind == rex.PaneChat || kind == rex.PaneAsk {
		typed = rex.Lines(ctx, os.Stdin)
	}
	n := 0
	if kind == rex.PaneArea {
		var err error
		if n, err = strconv.Atoi(what); err != nil || n < 1 || n > 6 {
			return fmt.Errorf("no area is %q", what)
		}
	}
	away := false
	for {
		moved := make(chan string, 1)
		c, err := app.here(ctx, moved)
		if err == nil {
			if away {
				fmt.Fprintln(app.Out, "  the service is back")
				away = false
			}
			w := rex.Watch{C: c, Moved: moved, Every: look}
			switch kind {
			case rex.PaneArea:
				err = rex.Area(ctx, w, h, dir, n, t)
			case rex.PaneChat:
				err = rex.Chat(ctx, w, dir, app.Out, typed)
			case rex.PaneCosts:
				err = rex.Costs(ctx, w, dir, app.Out)
			case rex.PaneAsk:
				err = rex.Ask(ctx, c, h, dir, what, app.Out, typed)
			default:
				err = fmt.Errorf("no pane is a %s", kind)
			}
			gone := false
			select {
			case <-c.Done():
				gone = true
			default:
			}
			c.Close()
			if !gone || ctx.Err() != nil {
				return err
			}
		}
		if !away {
			fmt.Fprintln(app.Out, "  the service is away; the pane waits for it")
			away = true
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(look):
		}
	}
}

// rexProjects lists the service's projects, one JSON object a line: what
// Rex's action to start a task offers to choose from.
func (app *App) rexProjects(ctx context.Context) int {
	c, err := app.here(ctx, nil)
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

// rexStart starts task on project in the service and opens its session,
// focused, once the task has its folder; it says the session's id, as
// JSON, for Rex's action to show it.
func (app *App) rexStart(ctx context.Context, project, task string) int {
	r, iflow, err := app.rexes()
	if err != nil {
		return app.fatal(err)
	}
	moved := make(chan string, 1)
	c, err := app.here(ctx, moved)
	if err != nil {
		return app.fatal(err)
	}
	defer c.Close()
	run, err := c.Start(ctx, protocol.StartParams{Project: project, Statement: task})
	if err != nil {
		return app.fatal(err)
	}
	if err := c.Watch(ctx, run); err != nil {
		return app.fatal(err)
	}
	wait, cancel := context.WithTimeout(ctx, app.bounds().Screen.Filled().Rex.Begins.D())
	defer cancel()
	for {
		if s, ok := c.Run(run); ok && s.Dir != "" {
			session, _, err := r.Open(ctx, iflow, lazygit(), s.Dir, true)
			if err != nil {
				return app.fatal(err)
			}
			return app.print(struct {
				Session string `json:"session_id"`
			}{session})
		}
		select {
		case <-wait.Done():
			return app.fatal(fmt.Errorf("the task was started, and has no folder yet: iflow rex opens it once it has"))
		case <-moved:
		}
	}
}

// print writes v as JSON.
func (app *App) print(v any) int {
	if err := json.NewEncoder(app.Out).Encode(v); err != nil {
		return app.fatal(err)
	}
	return OK
}

// rexAct does act to the task of the Rex session given by its id.
func (app *App) rexAct(ctx context.Context, act, session, text string) int {
	r, _, err := app.rexes()
	if err != nil {
		return app.fatal(err)
	}
	label, err := r.Label(ctx, session)
	if err != nil {
		return app.fatal(err)
	}
	c, err := app.here(ctx, nil)
	if err != nil {
		return app.fatal(err)
	}
	defer c.Close()
	ps, err := c.Projects(ctx)
	if err != nil {
		return app.fatal(err)
	}
	ch, err := rex.Named(ps, label)
	if err != nil {
		return app.fatal(err)
	}
	if err := rex.Act(ctx, c, ch.Dir, act, text, app.Out); err != nil {
		return app.fatal(err)
	}
	return OK
}
