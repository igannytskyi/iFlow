package flow

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/igannytskyi/iflow/internal/agent/llm"
	"github.com/igannytskyi/iflow/internal/sandbox"
	"github.com/igannytskyi/iflow/internal/tooling"
)

// The estate's tools run in two places: the project itself, and a copy of
// it in a folder of its own, where each unit's agent works and its checks
// run. A tool that is not installed, or does not run in either, stops
// every change that needs it, and not for anything a model did — on 12-06
// a toolchain's version was set only in a project its manager trusted, and
// a planner was blamed three times for it. It is found here, before a
// model is paid, and said as the environment's.

// probeTime bounds one probe: asking a tool its version takes a moment.
const probeTime = time.Minute

// environment says which of the estate's language's tools is not
// installed, or where its own tool does not run; "" where all is well.
func (r *Run) environment(ctx context.Context, prof profile) string {
	for _, tool := range prof.Tools {
		if _, err := exec.LookPath(tool); err != nil {
			return fmt.Sprintf("%s, which the estate's %s calls, is not installed here", tool, prof.Name)
		}
	}
	if len(prof.Probe) == 0 {
		return ""
	}
	copied, err := os.MkdirTemp("", "iflow-ws-")
	if err != nil {
		return fmt.Sprintf("a folder for a copy of the estate could not be made: %v", err)
	}
	defer os.RemoveAll(copied)
	for _, name := range tooling.Configs() {
		if b, err := os.ReadFile(filepath.Join(r.repo, name)); err == nil {
			if err := os.WriteFile(filepath.Join(copied, name), b, 0o644); err != nil {
				return fmt.Sprintf("a copy of the estate could not be made: %v", err)
			}
		}
	}
	for _, at := range []struct{ where, dir string }{
		{"the project", r.repo},
		{"a copy of it, where its agents work", copied},
	} {
		if said := probe(ctx, at.dir, prof.Probe); said != "" {
			return fmt.Sprintf("%s does not run in %s (%s): %s", shown(prof.Probe), at.where, at.dir, said)
		}
	}
	return ""
}

// probe runs cmd in dir as the estate's commands are run, and says why it
// did not run, or "".
func probe(ctx context.Context, dir string, cmd []string) string {
	ctx, cancel := context.WithTimeout(ctx, probeTime)
	defer cancel()
	c := exec.CommandContext(ctx, cmd[0], cmd[1:]...)
	c.Dir, c.Env = dir, sandbox.Env()
	out, err := c.CombinedOutput()
	if err == nil {
		return ""
	}
	if said := strings.TrimSpace(lastLines(string(out), 4)); said != "" {
		return said
	}
	return err.Error()
}

// ready asks every model and executor the run is carried with whether it
// can be used — its program installed, its key there, credit left — before
// anything is spent: what one lacks is the environment's to mend, and says
// which.
func (r *Run) ready(ctx context.Context) error {
	for _, x := range []any{r.cfg.Model, r.cfg.Reviewer, r.cfg.Planner, r.cfg.Executor} {
		if rd, ok := x.(llm.Readier); ok {
			if err := rd.Ready(ctx); err != nil {
				return err
			}
		}
	}
	return nil
}
