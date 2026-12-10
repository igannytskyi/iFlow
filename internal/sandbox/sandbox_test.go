package sandbox

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/igannytskyi/iflow/internal/console"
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

// What a command says is said, as it says it, in the console of who runs
// it, and is still what Run gives back.
func TestWhatACommandSaysIsSaidInItsConsole(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ctx := console.As(console.With(context.Background(), console.At(func() string { return dir })), "suite")
	ok, out, _ := Run(ctx, dir, []string{"sh", "-c", "echo said; echo erred >&2; exit 1"})
	if ok || !strings.Contains(out, "said") || !strings.Contains(out, "erred") {
		t.Errorf("Run gave %v, %q", ok, out)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "suite"+console.Ext))
	for _, want := range []string{"$ sh -c", "said", "erred", "— failed in"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("the console does not say %q:\n%s", want, b)
		}
	}
}
