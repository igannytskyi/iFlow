package cli

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/igannytskyi/iflow/internal/method/gate"
	"github.com/igannytskyi/iflow/internal/service"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// The reference suite reads, and every task names an estate that is there
// and asks for something. Whether its commits are in the history is said
// by iflow bench, which carries them, not by a copy that may have none.
func TestTheReferenceSuiteIsWhole(t *testing.T) {
	for _, name := range []string{"bench.json", "real.json"} {
		t.Run(name, func(t *testing.T) {
			file := filepath.Join(gate.Home(), "examples", name)
			b, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			var s suite
			if err := json.Unmarshal(b, &s); err != nil {
				t.Fatal(err)
			}
			for _, p := range s.problems(filepath.Dir(file), func(string) bool { return true }) {
				t.Error(p)
			}
		})
	}
}

// A suite that cannot be carried says why, each thing that keeps it: what
// a task lacks, and what of its right outcome the history does not hold.
func TestASuiteThatCannotBeCarriedSaysWhy(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "greeting"), 0o755); err != nil {
		t.Fatal(err)
	}
	s := suite{Tasks: []benchTask{
		{Name: "a", Estate: "greeting", Statement: "shout"},
		{Name: "a", Estate: "nowhere", Expect: "maybe"},
		{Name: "b", Estate: "greeting", Statement: "x", Commit: "c1", Judge: &benchJudge{From: "f1", Tests: []string{"x_test.go"}, Run: []string{"t"}}},
		{Name: "c", Estate: "greeting", Statement: "x", Judge: &benchJudge{From: "f1"}},
	}}
	got := s.problems(dir, func(rev string) bool { return rev != "f1:x_test.go" })
	want := []string{
		"a is named twice", "a asks for nothing", "a: no estate nowhere", `a expects "maybe", neither landed nor holds`,
		"b: f1:x_test.go is not in the framework's history",
		"c: a right outcome with no commit to start from, or nothing to judge by",
	}
	if !slices.Equal(got, want) {
		t.Errorf("said %q,\nwant %q", got, want)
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

// What landed is judged by the tests a person wrote with the right
// outcome, laid over it from the commit that holds them: they pass on a
// change that reaches it, and fail, saying why, on one that does not.
func TestWhatLandedIsJudgedByTheRightOutcome(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go toolchain")
	}
	home := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", home, "-c", "user.name=t", "-c", "user.email=t@localhost"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	put := func(dir, name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put(home, "go.mod", "module x\n\ngo 1.22\n")
	put(home, "x.go", "package x\n\nfunc Two() int { return 2 }\n")
	put(home, "x_test.go", "package x\n\nimport \"testing\"\n\nfunc TestTwo(t *testing.T) {\n\tif Two() != 2 {\n\t\tt.Fatal(\"not two\")\n\t}\n}\n")
	git("init", "-q")
	git("add", "-A")
	git("commit", "-qm", "two")
	j := benchJudge{From: git("rev-parse", "HEAD"), Tests: []string{"x_test.go"}, Run: []string{"go", "test", "-count=1", "."}}

	for body, want := range map[string]bool{"return 2": true, "return 3": false} {
		repo := t.TempDir()
		put(repo, "go.mod", "module x\n\ngo 1.22\n")
		put(repo, "x.go", "package x\n\nfunc Two() int { "+body+" }\n")
		right, said := judge(context.Background(), home, repo, j, time.Minute)
		if right != want || (!right && !strings.Contains(said, "not two")) {
			t.Errorf("%s judged %v: %s", body, right, said)
		}
	}
}

// Runs are summed per intent: how many landed and were right of how many.
func TestRunsAreSummedPerIntent(t *testing.T) {
	yes, no := true, false
	got := perIntent([]benchResult{
		{Task: "a", Outcome: "landed", OK: true, Right: &yes, USD: 1, Seconds: 60, Asked: 2},
		{Task: "b", Outcome: "stopped"},
		{Task: "a", Outcome: "landed", Right: &no, USD: 3, Seconds: 180},
	})
	if len(got) != 2 || got[0].task != "a" || got[0].runs != 2 || got[0].landed != 2 || got[0].right != 1 || got[0].ok != 1 {
		t.Fatalf("summed %+v", got)
	}
	if s := got[0].String(); !strings.Contains(s, "1 of 2 as expected (landed 2, right 1); per run $2.000, 2.0 min, 1.0 question(s)") {
		t.Errorf("said %q", s)
	}
	if s := got[1].String(); strings.Contains(s, "right") {
		t.Errorf("an intent with no right outcome known is said to have one: %q", s)
	}
}

// The bench answers yes to every question a task asks, the same words asked
// again among them, and the task is carried to its end.
func TestTheBenchAnswersTheSameQuestionAskedAgain(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	socket, dir := serveAskingTwice(t, ctx)
	var mu sync.Mutex
	follows := map[string]chan struct{}{}
	told := func(run string) chan struct{} {
		mu.Lock()
		defer mu.Unlock()
		if follows[run] == nil {
			follows[run] = make(chan struct{}, 1)
		}
		return follows[run]
	}
	follow := func(run string) <-chan struct{} { return told(run) }
	c, err := service.Dial(ctx, socket, "a test", func(run string) {
		select {
		case told(run) <- struct{}{}:
		default:
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	estate := filepath.Join(dir, "estate")
	if err := os.Mkdir(estate, 0o755); err != nil {
		t.Fatal(err)
	}
	res := benchOne(ctx, c, follow, dir, estate, benchTask{Name: "twice", Statement: "ask twice", Expect: "landed"}, false, protocol.RunVary{}, time.Minute)
	if !res.OK || res.Asked != 2 {
		t.Errorf("asked %d, came to %q: %s", res.Asked, res.Outcome, res.Why)
	}
}

// A flag of the bench left without its value, or given one it cannot read,
// is refused before anything is carried: an empty --replay would otherwise
// be a paid run of the models.
func TestABenchFlagWithoutItsValueIsRefused(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{"--replay"},
		{"--replay", "--keep"},
		{"--suite"},
		{"--parallel", "two"},
		{"--times", "0"},
	} {
		var out strings.Builder
		app := &App{Out: &out, Err: &out}
		if code := app.Bench(context.Background(), args); code != Misused {
			t.Errorf("%q came to %d, not refused:\n%s", args, code, out.String())
		}
	}
}
