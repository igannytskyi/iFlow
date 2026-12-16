package cli

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/igannytskyi/iflow/internal/agent/llm"
	"github.com/igannytskyi/iflow/internal/estate"
	"github.com/igannytskyi/iflow/internal/flow"
	"github.com/igannytskyi/iflow/internal/github"
	"github.com/igannytskyi/iflow/internal/machine"
	"github.com/igannytskyi/iflow/internal/screen/home"
	"github.com/igannytskyi/iflow/internal/service"
	"github.com/igannytskyi/iflow/internal/service/protocol"
	"github.com/igannytskyi/iflow/internal/worktree"
)

const serviceUsage = `usage: iflow service status     whether it runs, which build, since when, how many runs it carries
       iflow service start      start it, if none runs (a screen starts it as well)
       iflow service stop       end it; the runs it carries are kept, and the next one carries them on
       iflow service restart    end it and start this build, carrying its runs on
       iflow service busy       whether a run is at work now, not waiting on the person: fails while one is
       iflow service log        the last of what it said
       iflow service run        carry runs in this process, until it is stopped (what start runs)`

// Service is the service's life: iflow service <status|start|stop|restart|busy|log|run>.
func (app *App) Service(ctx context.Context, args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(app.Out, serviceUsage)
		return Misused
	}
	socket := protocol.Socket()
	switch args[0] {
	case "run":
		return app.Serve(ctx)
	case "status":
		c, err := service.Dial(ctx, socket, "iflow service", nil)
		if err != nil {
			fmt.Fprintf(app.Out, "no service runs at %s\n", socket)
			return OK
		}
		defer c.Close()
		app.describeService(c.Server(), socket)
		return OK
	case "busy":
		c, err := service.Dial(ctx, socket, "iflow service", nil)
		if err != nil {
			fmt.Fprintf(app.Out, "no service runs at %s\n", socket)
			return OK
		}
		defer c.Close()
		if n := c.Server().Working; n > 0 {
			fmt.Fprintf(app.Out, "%d run(s) at work: a restart now would cut them in the middle\n", n)
			return Failed
		}
		fmt.Fprintln(app.Out, "no run is at work")
		return OK
	case "start":
		c, err := service.Connect(ctx, app.bounds().Service, socket, "iflow service", nil)
		if err != nil {
			return app.fatal(err)
		}
		defer c.Close()
		app.describeService(c.Server(), socket)
		return OK
	case "stop", "restart":
		c, err := service.Dial(ctx, socket, "iflow service", nil)
		if err == nil {
			kept := c.Server().Running
			if err := service.Replace(ctx, app.bounds().Service, c, socket); err != nil {
				return app.fatal(err)
			}
			fmt.Fprintf(app.Out, "the service ended; %d run(s) kept, to be carried on by the next\n", kept)
		} else {
			fmt.Fprintf(app.Out, "no service ran at %s\n", socket)
		}
		if args[0] == "stop" {
			return OK
		}
		c, err = service.Start(ctx, app.bounds().Service, socket, "iflow service", nil)
		if err != nil {
			return app.fatal(err)
		}
		defer c.Close()
		app.describeService(c.Server(), socket)
		return OK
	case "log":
		b, err := os.ReadFile(service.LogFile(socket))
		if err != nil {
			return app.fatal(err)
		}
		fmt.Fprint(app.Out, lastLinesOf(string(b), 40))
		return OK
	}
	fmt.Fprintln(app.Out, serviceUsage)
	return Misused
}

// describeService says who the service at addr is, and whether this
// program is a later build of it. A service elsewhere was built there, of
// a commit the deploy put there: its log and its build are the server's.
func (app *App) describeService(s protocol.InitializeResult, addr string) {
	fmt.Fprintf(app.Out, "the service runs: process %d, build %s of %s, since %s, carrying %d run(s), %d at work\n  socket %s\n",
		s.PID, s.Build, s.BuiltAt.Format(time.DateTime), s.Since.Format(time.DateTime), s.Running, s.Working, addr)
	if protocol.Remote(addr) {
		fmt.Fprintln(app.Out, "  log    mise run server:log; a later commit goes there with mise run deploy")
		return
	}
	fmt.Fprintf(app.Out, "  log    %s\n", service.LogFile(addr))
	switch {
	case service.Older(s):
		id, at := service.Build()
		fmt.Fprintf(app.Out, "  this program is a later build (%s of %s): iflow service restart, or any screen opened, replaces it\n", id, at.Format(time.DateTime))
	case service.Later(s):
		id, at := service.Build()
		fmt.Fprintf(app.Out, "  the service is a later build (%s of %s): iflow service restart puts this program's build (%s of %s) in its place\n",
			s.Build, s.BuiltAt.Format(time.DateTime), id, at.Format(time.DateTime))
	}
}

func lastLinesOf(s string, n int) string {
	lines := strings.SplitAfter(s, "\n")
	return strings.Join(lines[max(0, len(lines)-n):], "")
}

// Serve carries runs for every screen that connects, until it is stopped:
// iflow service run. The socket is IFLOW_SOCKET, or beside the iflow
// configuration. Where IFLOW_LISTEN names an address of this machine's own,
// screens elsewhere are taken there too, over a WebSocket, with the token
// in the file IFLOW_TOKEN_FILE names: a server's front (Caddy) holds the
// certificate and passes them on.
func (app *App) Serve(ctx context.Context) int {
	socket := protocol.Socket()
	l, err := service.Listen(ctx, socket)
	if errors.Is(err, service.ErrRunning) {
		fmt.Fprintf(app.Out, "a service is listening at %s already\n", socket)
		return OK
	}
	if err != nil {
		return app.fatal(err)
	}
	// Where systemd keeps this service, screens wait for it across its
	// restarts rather than start one of their own beside it.
	if err := service.Keep(socket, os.Getenv(service.KeeperEnv)); err != nil {
		_ = l.Close()
		return app.fatal(err)
	}
	// The suites its runs carry share the machine as the person bounds it.
	machine.Share(app.bounds().Service.Filled().Heavy)
	ls, where := []net.Listener{l}, socket
	if addr := os.Getenv("IFLOW_LISTEN"); addr != "" {
		token, err := readToken(os.Getenv("IFLOW_TOKEN_FILE"))
		if err != nil {
			_ = l.Close()
			return app.fatal(err)
		}
		wl, err := protocol.ListenWebSocket(ctx, addr, token)
		if err != nil {
			_ = l.Close()
			return app.fatal(err)
		}
		ls, where = append(ls, wl), where+" and ws://"+addr+protocol.Path
	}
	id, at := service.Build()
	fmt.Fprintf(app.Out, "%s carrying runs for the screens at %s, build %s of %s, process %d\n",
		time.Now().Format(time.DateTime), where, id, at.Format(time.DateTime), os.Getpid())
	// A signal ends the service as iflow service stop does: its runs are
	// kept for the next, not cut off with the process's context.
	life := context.WithoutCancel(ctx)
	// A token for GitHub, where the service is given one, clones private
	// repositories and offers what lands as pull requests.
	gh := github.FromEnv()
	// Each intent is worked in a worktree of its own, where it can be kept.
	trees, err := worktree.Root()
	if err != nil {
		fmt.Fprintf(app.Out, "%v; intents are carried in copies of their estates\n", err)
	}
	config := func() (flow.Config, string) {
		cfg, problems := app.flowConfigLogged()
		cfg.GitHub, cfg.Worktrees = gh, trees
		return cfg, problems
	}
	svc := service.New(life, service.Config{Maker: service.FlowMaker{Config: config}, Gate: app.Gate, Estate: app.Estate.(*estate.Local), Person: person(),
		Projects: home.Projects, Model: func() llm.Model { cfg, _ := app.flowConfigLogged(); return cfg.Model }, KeepFile: service.KeepFile(socket),
		ProjectsDir: projectsDir(), GitHub: gh, Worktrees: trees, Keep: home.Add, Forget: home.Forget})
	stopped := make(chan struct{})
	defer close(stopped)
	go func() {
		select {
		case <-ctx.Done():
			res := svc.End()
			fmt.Fprintf(app.Out, "%s stopped by a signal; %d run(s) kept for the next\n", time.Now().Format(time.DateTime), len(res.Kept))
		case <-stopped:
		}
	}()
	err = svc.Serve(life, ls...)
	fmt.Fprintf(app.Out, "%s the service ended\n", time.Now().Format(time.DateTime))
	if err != nil {
		return app.fatal(err)
	}
	return OK
}

// flowConfigLogged is the configuration a run is carried with, saying on
// standard error what is wrong with the choice of models, if anything.
func (app *App) flowConfigLogged() (flow.Config, string) {
	cfg, problems := app.FlowConfig()
	if problems != "" {
		fmt.Fprintln(app.Err, problems)
	}
	return cfg, problems
}

// readToken is the token kept in file, which must be set: a service taking
// screens from elsewhere takes none without one.
func readToken(file string) (string, error) {
	if file == "" {
		return "", errors.New("IFLOW_LISTEN is set without IFLOW_TOKEN_FILE: a service taking screens from elsewhere needs a token")
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return "", fmt.Errorf("the token: %w", err)
	}
	return strings.TrimSpace(string(b)), nil
}

// projectsDir is where the service clones a repository a screen adds:
// IFLOW_PROJECTS where it is set, else projects in the person's home.
func projectsDir() string {
	if d := os.Getenv("IFLOW_PROJECTS"); d != "" {
		return d
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(h, "projects")
}
