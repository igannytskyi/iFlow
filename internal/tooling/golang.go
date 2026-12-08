package tooling

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

var goToolchain = Tool{
	Name: "Go toolchain",
	Env: func(getenv func(string) string, goos string) map[string]string {
		dirs := goDirs(getenv, goos)
		if out, err := exec.Command("go", "env", "GOPATH", "GOMODCACHE", "GOCACHE").Output(); err == nil {
			if v := strings.Split(strings.TrimSpace(string(out)), "\n"); len(v) == 3 {
				dirs["GOPATH"], dirs["GOMODCACHE"], dirs["GOCACHE"] = v[0], v[1], v[2]
			}
		}
		return dirs
	},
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
