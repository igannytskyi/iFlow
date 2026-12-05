package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/igannytskyi/iflow/internal/method/gate"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// The reference suite reads, and every task names an estate that is there
// and asks for something.
func TestTheReferenceSuiteIsWhole(t *testing.T) {
	file := filepath.Join(gate.Home(), "examples", "bench.json")
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var s suite
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, task := range s.Tasks {
		if names[task.Name] {
			t.Errorf("%s is named twice", task.Name)
		}
		names[task.Name] = true
		if task.Statement == "" {
			t.Errorf("%s asks for nothing", task.Name)
		}
		if st, err := os.Stat(filepath.Join(filepath.Dir(file), task.Estate)); err != nil || !st.IsDir() {
			t.Errorf("%s: no estate %s", task.Name, task.Estate)
		}
		if task.Expect != "" && task.Expect != "landed" && task.Expect != "holds" {
			t.Errorf("%s expects %q", task.Name, task.Expect)
		}
	}
}

// What --set varies is what the service carries the run with; anything
// else is refused.
func TestTheBenchVariesWhatItSays(t *testing.T) {
	v, err := varyOf(map[string]string{"review": "1", "attempts": "1", "repeat": "once", "division": "whole", "executor": "claude-code:haiku", "stronger": "claude-code:sonnet"})
	if err != nil {
		t.Fatal(err)
	}
	if v != (protocol.RunVary{Review: 1, Attempts: 1, Repeat: "once", Division: "whole", Executor: "claude-code:haiku", Stronger: "claude-code:sonnet"}) {
		t.Errorf("varied %+v", v)
	}
	for _, bad := range []map[string]string{{"review": "0"}, {"repeat": "thrice"}, {"division": "halves"}, {"speed": "fast"}} {
		if _, err := varyOf(bad); err == nil {
			t.Errorf("%v was taken", bad)
		}
	}
}

// A task at a commit is laid from the repository as it stood then: its
// tracked files and its history to there, on main, with no remote — and
// nothing written since.
func TestATaskAtACommitIsLaidAsItStood(t *testing.T) {
	src := t.TempDir()
	git := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@localhost"}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(src, name), []byte("package a\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git(src, "init", "-q")
	write("a.go")
	git(src, "add", "-A")
	git(src, "commit", "-qm", "one")
	one := git(src, "rev-parse", "HEAD")
	write("b.go")
	git(src, "add", "-A")
	git(src, "commit", "-qm", "two")
	two := git(src, "rev-parse", "HEAD")
	write("c.go")
	git(src, "add", "-A")
	git(src, "commit", "-qm", "three")
	write("later.go")

	repo := filepath.Join(t.TempDir(), "repo")
	if err := lay(src, repo, two); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"a.go": true, "b.go": true, "c.go": false, "later.go": false} {
		if _, err := os.Stat(filepath.Join(repo, name)); (err == nil) != want {
			t.Errorf("%s laid: %v, want %v", name, err == nil, want)
		}
	}
	if git(repo, "rev-parse", "HEAD") != two || git(repo, "rev-parse", "--abbrev-ref", "HEAD") != "main" {
		t.Error("the copy is not on main at the commit")
	}
	if err := exec.Command("git", "-C", repo, "cat-file", "-e", one+"^{commit}").Run(); err != nil {
		t.Error("the history before the commit was not laid")
	}
	if git(repo, "remote") != "" {
		t.Error("the copy keeps a remote to the repository it was copied from")
	}
}
