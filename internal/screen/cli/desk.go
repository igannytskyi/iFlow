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
	addr := protocol.Address()
	o := ui.Options{Model: model, Parallel: runtime.GOMAXPROCS(0),
		Projects: projects, Examples: examples,
		// The window is a screen of the service like any other: its runs go
		// on when it closes, and a terminal sees them as it does.
		Connect: func(changed func(string)) (*service.Client, error) {
			return service.Connect(ctx, app.bounds().Service, addr, "iflow desk", changed)
		}}
	if protocol.Remote(addr) {
		// The service is on a server, its projects there: the window keeps
		// a copy of their changes, one folder for each server.
		cache, err := os.UserCacheDir()
		if err != nil {
			return app.fatal(err)
		}
		o.Copies = filepath.Join(cache, "iflow", "copies", protocol.Host(addr))
		o.Projects, o.Examples = nil, nil
	}
	err = ui.Run(ctx, o)
	if err != nil {
		return app.fatal(err)
	}
	return OK
}
