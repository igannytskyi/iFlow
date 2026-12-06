package sandbox

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A command run in the sandbox writes under a home of its own, never the
// person's, and still finds the Go toolchain's caches where they were.
func TestACommandWritesUnderAHomeOfItsOwn(t *testing.T) {
	cmd := exec.Command("sh", "-c", `mkdir -p "$HOME/Library/Application Support/iflow" && echo x > "$HOME/Library/Application Support/iflow/models.json" && echo "$HOME"`)
	cmd.Env = Env()
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	home := strings.TrimSpace(string(out))
	mine, _ := os.UserHomeDir()
	if home == mine || !strings.Contains(filepath.Base(home), "iflow-home-") {
		t.Errorf("the command's home is %s, not one of its own", home)
	}
	if _, err := exec.LookPath("go"); err == nil {
		want, _ := exec.Command("go", "env", "GOMODCACHE").Output()
		got := exec.Command("go", "env", "GOMODCACHE")
		got.Env = Env()
		have, _ := got.Output()
		if strings.TrimSpace(string(have)) != strings.TrimSpace(string(want)) {
			t.Errorf("the module cache moved: %s, not %s", have, want)
		}
	}
}

// mise's tools are found where the person's mise keeps them, by the
// variables it reads, its own first, then XDG's, then the home's defaults.
func TestMiseIsToldWhereThePersonsToolsAre(t *testing.T) {
	home, xdg := t.TempDir(), t.TempDir()
	for _, d := range []string{".local/share/mise", "Library/Caches/mise", ".cache/mise"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(xdg, "mise"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"HOME": home, "XDG_CONFIG_HOME": xdg}
	got := miseDirs(func(k string) string { return env[k] }, "darwin")
	want := map[string]string{
		"MISE_DATA_DIR":   filepath.Join(home, ".local/share/mise"),
		"MISE_CACHE_DIR":  filepath.Join(home, "Library/Caches/mise"),
		"MISE_CONFIG_DIR": filepath.Join(xdg, "mise"),
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
	if linux := miseDirs(func(k string) string { return env[k] }, "linux"); linux["MISE_CACHE_DIR"] != filepath.Join(home, ".cache/mise") {
		t.Errorf("on Linux the cache is %q", linux["MISE_CACHE_DIR"])
	}
	env["MISE_DATA_DIR"] = "/nowhere/at/all"
	if d, ok := miseDirs(func(k string) string { return env[k] }, "linux")["MISE_DATA_DIR"]; ok {
		t.Errorf("a folder that is not there is handed on: %s", d)
	}
}

// A copy of a project made where the framework makes its copies is trusted
// by mise, beside whatever the person trusts already.
func TestTheCopiesAreTrusted(t *testing.T) {
	got := filepath.SplitList(trusted("/srv/mine"))
	if got[0] != os.TempDir() || got[len(got)-1] != "/srv/mine" {
		t.Errorf("trusted %v", got)
	}
}

// Where go cannot be asked, its modules and its build cache are where Go
// itself keeps them, found from the person's environment and home.
func TestGosCachesAreFoundWithoutGo(t *testing.T) {
	env := map[string]string{"HOME": "/home/iflow"}
	get := func(k string) string { return env[k] }
	want := map[string]string{"GOPATH": "/home/iflow/go", "GOMODCACHE": "/home/iflow/go/pkg/mod", "GOCACHE": "/home/iflow/.cache/go-build"}
	if got := goDirs(get, "linux"); !maps.Equal(got, want) {
		t.Errorf("on Linux: %v", got)
	}
	if got := goDirs(get, "darwin")["GOCACHE"]; got != "/home/iflow/Library/Caches/go-build" {
		t.Errorf("on a Mac the build cache is %s", got)
	}
	env["GOPATH"], env["XDG_CACHE_HOME"] = "/srv/go:/other", "/srv/cache"
	got := goDirs(get, "linux")
	if got["GOPATH"] != "/srv/go" || got["GOMODCACHE"] != "/srv/go/pkg/mod" || got["GOCACHE"] != "/srv/cache/go-build" {
		t.Errorf("with the person's own: %v", got)
	}
}
