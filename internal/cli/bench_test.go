package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/igannytskyi/iflow/internal/gate"
	"github.com/igannytskyi/iflow/internal/protocol"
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
// tracked files, and nothing written since.
func TestATaskAtACommitIsLaidAsItStood(t *testing.T) {
	src := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", src, "-c", "user.name=t", "-c", "user.email=t@localhost"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q")
	if err := os.WriteFile(filepath.Join(src, "a.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "-A")
	git("commit", "-qm", "one")
	out, err := exec.Command("git", "-C", src, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "later.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(t.TempDir(), "repo")
	if err := lay(src, repo, strings.TrimSpace(string(out))); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repo, "a.go")); err != nil {
		t.Error("the file of the commit was not laid")
	}
	if _, err := os.Stat(filepath.Join(repo, "later.go")); err == nil {
		t.Error("a file written after the commit was laid")
	}
}
