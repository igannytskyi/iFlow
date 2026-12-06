package flow

import (
	"context"
	"os/exec"
	"strings"
	"sync"

	"github.com/igannytskyi/iflow/internal/lsp"
)

// A unit's agent is told what is wrong with a file it just wrote by the
// language's server, where one is installed: what an editor underlines,
// in a moment, where the language's build takes seconds or, for a language
// with none, says nothing. The server is started on the unit's copy when
// it is first asked, and ended with the unit.

// diagnoser is the language server of one unit's copy.
type diagnoser struct {
	root    string
	command []string

	mu     sync.Mutex
	server *lsp.Server
	failed error // why the server could not be had; the build is asked instead
}

// serverFor is the first of a language's servers installed here, or nil.
func serverFor(l language) []string {
	for _, s := range l.servers {
		if p, err := exec.LookPath(s[0]); err == nil {
			return append([]string{p}, s[1:]...)
		}
	}
	return nil
}

// diagnose is what the server finds wrong with files: whether any is an
// error, and the errors, one a line. An error is returned only where the
// server could not be asked.
func (d *diagnoser) diagnose(ctx context.Context, files []string) (bool, string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.failed != nil {
		return false, "", d.failed
	}
	if d.server == nil {
		s, err := lsp.Start(ctx, d.root, d.command)
		if err != nil {
			d.failed = err
			return false, "", err
		}
		d.server = s
	}
	diags, err := d.server.Diagnose(ctx, files)
	if err != nil {
		return false, "", err
	}
	var errs []string
	for _, g := range diags {
		if g.Error {
			errs = append(errs, g.String())
		}
	}
	return len(errs) == 0, strings.Join(errs, "\n"), nil
}

// close ends the server, if one was started, waiting as long as ctx lets
// it end by itself.
func (d *diagnoser) close(ctx context.Context) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.server != nil {
		d.server.Close(ctx)
		d.server = nil
	}
}
