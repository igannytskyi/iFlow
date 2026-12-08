package tooling

import (
	"os"
	"path/filepath"
	"strings"
)

var mise = Tool{
	Name:    "mise",
	Configs: []string{"mise.toml", ".mise.toml", ".tool-versions"},
	Env: func(getenv func(string) string, goos string) map[string]string {
		dirs := miseDirs(getenv, goos)
		dirs["MISE_TRUSTED_CONFIG_PATHS"] = trusted(getenv("MISE_TRUSTED_CONFIG_PATHS"))
		return dirs
	},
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
