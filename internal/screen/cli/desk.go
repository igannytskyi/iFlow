//go:build !nowindow

package cli

import (
	"context"
	"os"
	"path/filepath"
	"runtime"

	"github.com/igannytskyi/iflow"
	"github.com/igannytskyi/iflow/internal/method"
	"github.com/igannytskyi/iflow/internal/method/gate"
	"github.com/igannytskyi/iflow/internal/screen/ui"
	"github.com/igannytskyi/iflow/internal/service"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// Desk opens the workbench on the projects named beside those it remembers,
// or on the examples that come with the framework when there are none.
func (app *App) Desk(ctx context.Context, projects []string) int {
	model, err := method.Load(iflow.Texts)
	if err != nil {
		return app.fatal(err)
	}
	var examples []string
	entries, _ := os.ReadDir(filepath.Join(gate.Home(), "examples"))
	for _, e := range entries {
		if e.IsDir() {
			examples = append(examples, filepath.Join(gate.Home(), "examples", e.Name()))
		}
	}
	o := ui.Options{Model: model, Parallel: runtime.GOMAXPROCS(0),
		Projects: projects, Examples: examples,
		// The window is a screen of each service like any other: its runs
		// go on when it closes, and a terminal sees them as it does.
		Services: []ui.Service{app.deskService(ctx, thisMachine(), protocol.Socket(), "")}}
	if r, err := protocol.LoadRemote(); err == nil && r.Address != "" {
		// A server's too: its projects are there, and the window keeps a
		// copy of their changes, one folder for each server.
		cache, err := os.UserCacheDir()
		if err != nil {
			return app.fatal(err)
		}
		host := protocol.Host(r.Address)
		o.Services = append(o.Services, app.deskService(ctx, host, r.Address, filepath.Join(cache, "iflow", "copies", host)))
	}
	err = ui.Run(ctx, o)
	if err != nil {
		return app.fatal(err)
	}
	return OK
}

// deskService is the service at addr as the window speaks to it, under
// name; copies is where it keeps the copies of a server's projects.
func (app *App) deskService(ctx context.Context, name, addr, copies string) ui.Service {
	return ui.Service{Name: name, Copies: copies, Connect: func(changed func(string)) (*service.Client, error) {
		return service.Connect(ctx, app.bounds().Service, addr, "iflow desk", changed)
	}}
}

// thisMachine is what the window calls the service on this machine.
func thisMachine() string {
	if runtime.GOOS == "darwin" {
		return "this Mac"
	}
	return "this machine"
}
