// Package sandbox is the environment a project's own commands run in when
// the framework runs them — its tests, its build, an agent's check: the
// person's own, but with a home of its own, so that nothing those commands
// write lands in the person's configuration: a test written by an agent
// may write anywhere its home leads.
package sandbox

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/igannytskyi/iflow/internal/console"
	"github.com/igannytskyi/iflow/internal/machine"
	"github.com/igannytskyi/iflow/internal/tooling"
)

var (
	once sync.Once
	env  []string
)

// Env is the environment a project's command runs in: the person's, its
// home a fresh folder of its own, and told where the person's tools keep
// what it needs — found from the person's home, by the tools' plug-ins —
// so that nothing is fetched or built again for want of them.
func Env() []string {
	once.Do(func() {
		home, err := os.MkdirTemp("", "iflow-home-")
		if err != nil {
			env = os.Environ()
			return
		}
		keep := tooling.Env(os.Getenv, runtime.GOOS)
		keep["HOME"], keep["XDG_CONFIG_HOME"] = home, home+"/.config"
		for _, kv := range os.Environ() {
			k, _, _ := strings.Cut(kv, "=")
			if _, set := keep[k]; !set {
				env = append(env, kv)
			}
		}
		for k, v := range keep {
			if v != "" {
				env = append(env, k+"="+v)
			}
		}
	})
	return env
}

// Run runs cmd in dir, in the sandbox's environment, holding a share of
// the machine while it runs; it says whether it passed, what it said, and
// how long it took. What it says is said as it says it in ctx's console.
func Run(ctx context.Context, dir string, cmd []string) (bool, string, time.Duration) {
	release, err := machine.Hold(ctx)
	if err != nil {
		return false, err.Error(), 0
	}
	defer release()
	c := exec.CommandContext(ctx, cmd[0], cmd[1:]...)
	c.Dir, c.Env = dir, Env()
	shown, done := console.Command(ctx, dir, cmd)
	var out bytes.Buffer
	c.Stdout = io.MultiWriter(&out, shown)
	c.Stderr = c.Stdout
	began := time.Now()
	err = c.Run()
	took := time.Since(began)
	done(err == nil, took)
	return err == nil, out.String(), took
}

// Resolve turns a command as a record names it into one that can be run in
// dir: a file the project keeps by its path there, anything else from PATH.
func Resolve(dir string, cmd []string) []string {
	out := slices.Clone(cmd)
	if p := filepath.Join(dir, cmd[0]); regular(p) {
		out[0] = p
	} else if p, err := exec.LookPath(cmd[0]); err == nil {
		out[0] = p
	}
	return out
}

func regular(p string) bool { st, err := os.Stat(p); return err == nil && st.Mode().IsRegular() }
