package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/igannytskyi/iflow/internal/screen/rex"
	"github.com/igannytskyi/iflow/internal/service"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// Rex carries the service's intents in Rex: iflow rex [project | change]
// lays out the workbench — one session, a tab for each intent still open
// — for every project's intents where none is named, and goes on laying
// it out as intents begin, stop and land, until it is stopped. It asks
// the service of this machine, whose folders its panes read.
//
// What Rex runs: --pane <kind> <change> [file] is one pane of an intent's
// tab — its kind one of intents, chat, changes, progress, a document by
// its file, new; --projects lists the service's projects, and --open the
// intents still open, one JSON object a line; --start <project> <words>
// begins an intent and makes its tab, saying where it is; --act <act>
// <change> [text] does to an intent what its chat would.
func (app *App) Rex(ctx context.Context, args []string) int {
	const usage = "usage: iflow rex [project | change]\n       iflow rex --pane <kind> <change> [file] | --projects | --open | --start <project> <words> | --act <act> <change> [text]"
	switch {
	case len(args) >= 2 && len(args) <= 4 && args[0] == "--pane":
		rest := append(slices.Clone(args[2:]), "", "")
		return app.rexPane(ctx, args[1], rest[0], rest[1])
	case len(args) == 1 && args[0] == "--projects":
		return app.rexProjects(ctx)
	case len(args) == 1 && args[0] == "--open":
		return app.rexOpen(ctx)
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
	err = r.Follow(ctx, iflow, shown, app.bounds().Screen.Filled().Looked.D(), func(tab string) {
		fmt.Fprintf(app.Out, "  %s is opened\n", tab)
	})
	if err != nil {
		return app.fatal(err)
	}
	return OK
}

// rexes is the rex program, and this one, which Rex's panes run on this
// one's PATH.
func (app *App) rexes() (rex.CLI, rex.Program, error) {
	r, err := rex.Find(os.Getenv)
	if err != nil {
		return r, rex.Program{}, err
	}
	bin, err := os.Executable()
	return r, rex.Program{Bin: bin, Path: filepath.SplitList(os.Getenv("PATH"))}, err
}

// lazygit is the lazygit program, where there is one: an intent's git.
func lazygit() string { return found("lazygit") }

// less is where less is, "" where it is not on the PATH.
func less() string { return found("less") }

// found is where the program named is on the PATH, "" where it is not.
func found(name string) string {
	p, err := exec.LookPath(name)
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

// rexPane is one pane of kind of the intent in dir — a document's, by
// its file — until it is stopped; run again from a later build of iflow
// as soon as one is put in its place.
func (app *App) rexPane(ctx context.Context, kind, dir, file string) int {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	bounds := app.bounds().Screen.Filled().Rex
	go renew(ctx, bounds.Renew.D())
	r, iflow, err := app.rexes()
	if err != nil {
		return app.fatal(err)
	}
	h := rex.Here{CLI: r, Block: os.Getenv("REX_BLOCK"), Iflow: iflow}
	if h.Block != "" && (kind == rex.PaneIntents || kind == rex.PaneNew) {
		if h.Session, err = r.Holding(ctx, h.Block); err != nil {
			return app.fatal(err)
		}
	}
	t := rex.Term{In: os.Stdin, Out: app.Out}
	switch kind {
	case rex.PaneDoc:
		err = rex.Doc(ctx, dir, file, bounds.Look.D(), t)
	case rex.PaneProgress:
		err = rex.Progress(ctx, dir, bounds.Read.D(), &t)
	case rex.PaneChanges:
		err = rex.Changes(ctx, dir, lazygit(), less(), bounds.Look.D(), bounds.Changes.D(), os.Stdin, os.Stdout)
	default:
		err = app.served(ctx, kind, dir, h, &t)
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
func (app *App) served(ctx context.Context, kind, dir string, h rex.Here, t *rex.Term) error {
	bounds := app.bounds().Screen.Filled().Rex
	var typed <-chan string
	if kind == rex.PaneChat || kind == rex.PaneNew {
		typed = rex.Lines(ctx, os.Stdin)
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
			w := rex.Watch{C: c, Moved: moved, Every: bounds.Look.D()}
			switch kind {
			case rex.PaneIntents:
				err = rex.Intents(ctx, w, h, dir, t)
			case rex.PaneChat:
				err = rex.Chat(ctx, w, dir, app.Out, typed)
			case rex.PanePhases:
				err = rex.Phases(ctx, w, dir, t)
			case rex.PaneNew:
				err = rex.NewIntent(ctx, c, h, moved, bounds.Begins.D(), app.Out, typed)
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
		case <-time.After(bounds.Look.D()):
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

// rexOpen lists the intents still open, one JSON object a line, with
// what each asks the person where it asks: what Rex's actions on an
// intent offer to choose from.
func (app *App) rexOpen(ctx context.Context) int {
	c, err := app.here(ctx, nil)
	if err != nil {
		return app.fatal(err)
	}
	defer c.Close()
	ps, err := c.Projects(ctx)
	if err != nil {
		return app.fatal(err)
	}
	runs, err := c.Runs(ctx)
	if err != nil {
		return app.fatal(err)
	}
	shown, _ := rex.Open(ps, "")
	tabs := rex.TabsOf(shown)
	enc := json.NewEncoder(app.Out)
	for _, s := range shown {
		asks := ""
		for _, r := range runs {
			if r.Dir == s.Dir && !r.Finished {
				asks = r.Question
			}
		}
		if err := enc.Encode(struct {
			Dir      string `json:"dir"`
			Name     string `json:"name"`
			Project  string `json:"project"`
			Question string `json:"question,omitempty"`
		}{s.Dir, tabs[s.Dir], filepath.Base(s.Project), asks}); err != nil {
			return app.fatal(err)
		}
	}
	return OK
}

// rexStart begins an intent on project in the service and makes its tab,
// once it has its folder; it says, as JSON, the workbench and the tab, for
// Rex's action to show them where the person asked.
func (app *App) rexStart(ctx context.Context, project, words string) int {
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
	run, err := c.Start(ctx, protocol.StartParams{Project: project, Statement: words})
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
			ps, err := c.Projects(ctx)
			if err != nil {
				return app.fatal(err)
			}
			shown, _ := rex.Open(ps, "")
			if _, _, err := r.Open(ctx, iflow, shown); err != nil {
				return app.fatal(err)
			}
			session, tab, err := r.Tab(ctx, rex.TabsOf(shown)[s.Dir])
			if err != nil {
				return app.fatal(err)
			}
			return app.print(struct {
				Session string `json:"session_id"`
				Window  string `json:"window_id"`
			}{session, tab})
		}
		select {
		case <-wait.Done():
			return app.fatal(fmt.Errorf("the intent was begun, and has no folder yet: its tab opens once it has"))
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

// rexAct does act to the intent in dir.
func (app *App) rexAct(ctx context.Context, act, dir, text string) int {
	c, err := app.here(ctx, nil)
	if err != nil {
		return app.fatal(err)
	}
	defer c.Close()
	ps, err := c.Projects(ctx)
	if err != nil {
		return app.fatal(err)
	}
	if _, err := rex.Known(ps, dir); err != nil {
		return app.fatal(err)
	}
	if err := rex.Act(ctx, c, dir, act, text, app.Out); err != nil {
		return app.fatal(err)
	}
	return OK
}
