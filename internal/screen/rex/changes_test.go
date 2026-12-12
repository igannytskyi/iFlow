package rex

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// An intent with no worktree has its change shown as its folder keeps it,
// file by file; one that wrote nothing shows nothing.
func TestAChangeKeptOutsideAWorktreeIsShownAsItsFolderKeepsIt(t *testing.T) {
	t.Parallel()
	estate := t.TempDir()
	dir := filepath.Join(estate, "changes", "x")
	if err := os.MkdirAll(filepath.Join(dir, "candidates"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := kept(dir); got != "" {
		t.Fatalf("a change that wrote nothing is shown as %q", got)
	}
	for rel, text := range map[string]string{
		"baseline/shout.go.before":            "package x\n",
		"candidates/CA-001-01/files/shout.go": "package x\n\nfunc Shout() {}\n",
		"candidates/CA-001-01/CHANGES":        "changed shout.go\n",
		"candidates/CA-001-01/trace.jsonl":    "",
		"../../shout.go":                      "package x\n",
	} {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got := plain(kept(dir))
	if !strings.Contains(got, "shout.go +2 −0") || !strings.Contains(got, "+func Shout() {}") || !strings.Contains(got, "no worktree") {
		t.Errorf("shown as:\n%s", got)
	}
}

// Without less, what is shown is written once and held until it moves.
func TestAChangeShownWithoutLessIsWrittenUntilItMoves(t *testing.T) {
	t.Parallel()
	out, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	calls := 0
	moved := func() bool { calls++; return calls > 1 }
	if err := page(context.Background(), "+func Shout() {}\n", "", time.Millisecond, moved, nil, out); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(out.Name())
	if !strings.Contains(string(b), "+func Shout() {}") || calls < 2 {
		t.Errorf("wrote %q, looked %d time(s)", b, calls)
	}
}

// A change that shows nothing says why, as its folder stands: no code yet
// before its execution, nothing kept once it stopped, gone once it landed.
func TestAChangeThatShowsNothingSaysWhy(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, step := range []struct{ file, text, want string }{
		{"record.jsonl", `{"n":1,"stage":"intent","object":"INT-1","note":"x"}` + "\n", "no code is written yet"},
		{"04-execution.json", "{}", "nothing is written yet"},
		{"record.jsonl", `{"n":2,"stage":"stopped","object":"INT-1","note":"x"}` + "\n", "it stopped, and nothing it wrote is kept"},
		{"06-landing.json", "{}", "it landed"},
	} {
		write(step.file, step.text)
		if got := empty(dir); !strings.HasPrefix(got, step.want) {
			t.Errorf("after %s, said %q, want %q", step.file, got, step.want)
		}
	}
}
