// Package sandbox is the environment a project's own commands run in when
// the framework runs them — its tests, its build, an agent's check: the
// person's own, but with a home of its own, so that nothing those commands
// write lands in the person's configuration. Tests written by an agent can
// write anywhere their home leads; on 11-23 one wrote the person's
// models.json.
package sandbox

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/igannytskyi/iflow/internal/machine"
)

var (
	once sync.Once
	env  []string
)

// Env is the environment a project's command runs in: the person's, its
// home a fresh folder of its own, and the Go toolchain's caches and mise's
// tools where they were — found from the person's home — so that nothing is
// fetched or built again for want of them, and a project that pins its
// tools in a mise.toml finds them.
func Env() []string {
	once.Do(func() {
		home, err := os.MkdirTemp("", "iflow-home-")
		if err != nil {
			env = os.Environ()
			return
		}
		keep := goDirs(os.Getenv, runtime.GOOS)
		if out, err := exec.Command("go", "env", "GOPATH", "GOMODCACHE", "GOCACHE").Output(); err == nil {
			v := strings.Split(strings.TrimSpace(string(out)), "\n")
			if len(v) == 3 {
				keep["GOPATH"], keep["GOMODCACHE"], keep["GOCACHE"] = v[0], v[1], v[2]
			}
		}
		for k, v := range miseDirs(os.Getenv, runtime.GOOS) {
			keep[k] = v
		}
		keep["MISE_TRUSTED_CONFIG_PATHS"] = trusted(os.Getenv("MISE_TRUSTED_CONFIG_PATHS"))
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

// miseDirs is where mise keeps, for the person, the tools it installed, what
// it downloaded, and the tools their own configuration names — as mise
// finds them from the person's home — each that exists, by the variable
// that tells mise where it is. With a home of its own and without them, a
// command finds none of the tools a project pins. Where mise keeps which
// configurations are trusted is not among them: a command does not write
// there; the copies are trusted by trusted instead.
func miseDirs(getenv func(string) string, goos string) map[string]string {
	home := getenv("HOME")
	or := func(v, xdg, under string) string {
		switch {
		case getenv(v) != "":
			return getenv(v)
		case getenv(xdg) != "":
			return filepath.Join(getenv(xdg), "mise")
		case home == "":
			return ""
		}
		return filepath.Join(home, under)
	}
	cache := filepath.Join(".cache", "mise")
	if goos == "darwin" {
		cache = filepath.Join("Library", "Caches", "mise")
	}
	dirs := map[string]string{}
	for k, d := range map[string]string{
		"MISE_DATA_DIR":   or("MISE_DATA_DIR", "XDG_DATA_HOME", filepath.Join(".local", "share", "mise")),
		"MISE_CACHE_DIR":  or("MISE_CACHE_DIR", "XDG_CACHE_HOME", cache),
		"MISE_CONFIG_DIR": or("MISE_CONFIG_DIR", "XDG_CONFIG_HOME", filepath.Join(".config", "mise")),
	} {
		if st, err := os.Stat(d); d != "" && err == nil && st.IsDir() {
			dirs[k] = d
		}
	}
	return dirs
}

// trusted is what mise is told to trust, with the folder the framework's
// copies of a project are made in: a copy's mise.toml is the project's
// own, which the person trusts where it is, and a copy is made anew for
// every unit, at a path nobody trusted before.
func trusted(had string) string {
	paths := []string{os.TempDir()}
	if real, err := filepath.EvalSymlinks(os.TempDir()); err == nil && real != paths[0] {
		paths = append(paths, real)
	}
	if had != "" {
		paths = append(paths, had)
	}
	return strings.Join(paths, string(os.PathListSeparator))
}

// goDirs is where Go keeps, for the person, its modules and what it built,
// as Go itself finds them from the person's environment and home: what a
// command is handed where go cannot be asked here — a go that mise puts on
// the path only inside a project that pins it, as on a server, where the
// service runs from a home that pins none. Without them, a command whose
// home is its own fetches every module and builds everything again.
func goDirs(getenv func(string) string, goos string) map[string]string {
	home := getenv("HOME")
	gopath, _, _ := strings.Cut(getenv("GOPATH"), string(os.PathListSeparator))
	if gopath == "" && home != "" {
		gopath = filepath.Join(home, "go")
	}
	modcache := getenv("GOMODCACHE")
	if modcache == "" && gopath != "" {
		modcache = filepath.Join(gopath, "pkg", "mod")
	}
	cache := getenv("GOCACHE")
	if cache == "" {
		switch {
		case goos == "darwin" && home != "":
			cache = filepath.Join(home, "Library", "Caches", "go-build")
		case getenv("XDG_CACHE_HOME") != "":
			cache = filepath.Join(getenv("XDG_CACHE_HOME"), "go-build")
		case home != "":
			cache = filepath.Join(home, ".cache", "go-build")
		}
	}
	dirs := map[string]string{}
	for k, v := range map[string]string{"GOPATH": gopath, "GOMODCACHE": modcache, "GOCACHE": cache} {
		if v != "" {
			dirs[k] = v
		}
	}
	return dirs
}

// Run runs cmd in dir, in the sandbox's environment, holding a share of
// the machine while it runs; it says whether it passed, what it said, and
// how long it took.
func Run(ctx context.Context, dir string, cmd []string) (bool, string, time.Duration) {
	release, err := machine.Hold(ctx)
	if err != nil {
		return false, err.Error(), 0
	}
	defer release()
	c := exec.CommandContext(ctx, cmd[0], cmd[1:]...)
	c.Dir, c.Env = dir, Env()
	began := time.Now()
	out, err := c.CombinedOutput()
	return err == nil, string(out), time.Since(began)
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
