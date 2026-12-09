package flow

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/igannytskyi/iflow/internal/estate"
	"github.com/igannytskyi/iflow/internal/github"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/method/gate"
	"github.com/igannytskyi/iflow/internal/method/meta"
)

// Two changes in flight on the same ground: when another lands on the lines
// of a file while this one is carried out, this one stops before it is
// judged rather than undo it, and says why.
func TestALandingDoesNotUndoAnotherChange(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	est := estate.NewLocal()
	other := "package greet\n\n// changed by another change\nfunc Greet(n string) string { return \"Hi, \" + n }\n"
	cfg := Config{
		Model: stubModel{answer: spec},
		Executor: stubExecutor{files: map[string]string{
			"shout_test.go": "package greet\n\nimport \"testing\"\n\nfunc TestShout(t *testing.T) {\n\tif Shout(\"a\") != \"HELLO, A\" {\n\t\tt.Fatal()\n\t}\n}\n",
			"greet.go":      "package greet\n\nimport \"strings\"\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n\nfunc Shout(n string) string { return strings.ToUpper(Greet(n)) }\n",
		}, meanwhile: func() { _ = os.WriteFile(filepath.Join(repo, "greet.go"), []byte(other), 0o644) }},
		Estate: est, Gate: gate.New(est), Person: "a test",
	}
	var run *Run
	run = New(cfg, repo, "make it possible to shout the greeting", func() {
		if v := run.View(); v.Question != "" {
			go run.Accept()
		}
	})
	err := run.Start(context.Background())
	if err == nil {
		t.Fatal("the change landed on ground that moved under it")
	}
	if v := run.View(); v.Areas[5] != Failed {
		t.Errorf("areas: %v", v.Areas)
	}
	if b, _ := os.ReadFile(filepath.Join(repo, "greet.go")); string(b) != other {
		t.Errorf("the other change was undone:\n%s", b)
	}
	if !strings.Contains(err.Error(), "greet.go was changed") && !strings.Contains(fmt.Sprint(run.View().Steps), "greet.go was changed") {
		t.Errorf("the landing does not say what moved: %v", err)
	}
}

// A change whose ground moved, where the other change's edits are apart
// from its own, lands merged with them: neither undoes the other, and the
// record says the suite passed on the merged ground.
func TestAMovedChangeLandsMerged(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	est := estate.NewLocal()
	other := "// Package greet greets.\npackage greet\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n"
	cfg := Config{
		Model: stubModel{answer: spec},
		Executor: stubExecutor{files: map[string]string{
			"shout_test.go": "package greet\n\nimport \"testing\"\n\nfunc TestShout(t *testing.T) {\n\tif Shout(\"a\") != \"HELLO, A\" {\n\t\tt.Fatal()\n\t}\n}\n",
			"greet.go":      "package greet\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n\nfunc Shout(n string) string { return \"HELLO, \" + strings.ToUpper(n) }\n\nvar _ = strings.ToUpper\n",
		}, meanwhile: func() { _ = os.WriteFile(filepath.Join(repo, "greet.go"), []byte(other), 0o644) }},
		Estate: est, Gate: gate.New(est), Person: "a test",
	}
	// The stub's greet.go needs strings imported; the import goes where
	// the other change does not reach.
	files := cfg.Executor.(stubExecutor).files
	files["greet.go"] = strings.Replace(files["greet.go"], "package greet\n\nfunc Greet", "package greet\n\nimport \"strings\"\n\nfunc Greet", 1)
	var run *Run
	run = New(cfg, repo, "make it possible to shout the greeting", func() {
		if v := run.View(); v.Question != "" {
			go run.Accept()
		}
	})
	if err := run.Start(context.Background()); err != nil {
		for _, s := range run.View().Steps {
			t.Logf("%d %s", s.Area, s.Text)
		}
		t.Fatalf("the change did not land: %v", err)
	}
	b, _ := os.ReadFile(filepath.Join(repo, "greet.go"))
	if s := string(b); !strings.Contains(s, "// Package greet greets.") || !strings.Contains(s, "func Shout") {
		t.Errorf("one change undid the other:\n%s", s)
	}
	if rec, _ := os.ReadFile(filepath.Join(run.View().Dir, "record.md")); !strings.Contains(string(rec), "merged onto the estate as it is now") {
		t.Errorf("the record does not say the change was merged:\n%s", rec)
	}
}

// A landing whose commit cannot be made stands, and says why it was not
// committed: silence is the one unacceptable result.
func TestALandingNotCommittedSaysWhy(t *testing.T) {
	repo, dir := t.TempDir(), t.TempDir()
	for _, args := range [][]string{{"init", "--quiet", repo}, {"-C", repo, "remote", "add", "origin", "https://github.com/acme/tool.git"}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	r := New(Config{GitHub: &github.Client{Token: "t", API: "http://127.0.0.1:0"}}, repo, "Greet the person", func() {})
	r.dir, r.slug, r.n = dir, "greet", 1
	if !r.published(context.Background()) {
		t.Fatal("an estate whose origin is on GitHub is not published")
	}
	if c, _ := r.commit(context.Background(), meta.Landing{Schema: meta.SchemaVersion, Name: "greet"}, []string{"a.txt"}); c != "" {
		t.Fatalf("committed %s without GitHub saying whose the token is", c)
	}
	cs, err := artifact.ReadRecord(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 1 || !strings.HasPrefix(cs[0].Note, "not committed: GitHub does not say whose the token is") {
		t.Errorf("recorded %+v", cs)
	}
	steps := r.View().Steps
	if !strings.Contains(steps[len(steps)-1].Text, "could not be committed") {
		t.Errorf("said %+v", steps)
	}
}

// A change carried on an estate whose origin is on GitHub is committed on
// its own branch and offered from there: the estate is put back on main as
// it was, and main moves only when the change is merged, so a change closed
// unmerged is under no run after it.
func TestALandingLeavesTheEstatesBranchAsItWas(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	repo, bare := estateFixture(t), t.TempDir()
	git := func(dir string, args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git(bare, "init", "--quiet", "--bare", "--initial-branch=main")
	git(repo, "init", "--quiet", "--initial-branch=main")
	const origin = "https://github.com/acme/tool.git"
	git(repo, "remote", "add", "origin", origin)
	git(repo, "config", "url."+bare+".insteadOf", origin)
	git(repo, "add", ".")
	git(repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "--quiet", "-m", "first")
	git(repo, "push", "--quiet", "origin", "main")
	first := git(repo, "rev-parse", "HEAD")

	var pulls []string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /user":
			w.Write([]byte(`{"id": 7, "login": "ada"}`))
		case "POST /repos/acme/tool/pulls":
			pulls = append(pulls, r.URL.Path)
			w.WriteHeader(http.StatusCreated)
			w.Write([]byte(`{"html_url": "https://github.com/acme/tool/pull/1"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()

	est := estate.NewLocal()
	var prompts []string
	cfg := Config{Model: stubModel{spec, &prompts}, Executor: stubExecutor{files: shoutFiles},
		Estate: est, Gate: gate.New(est), Person: "a test", One: true,
		GitHub: &github.Client{Token: "t", API: api.URL}}
	var run *Run
	run = New(cfg, repo, "make it possible to shout the greeting", func() {
		if v := run.View(); v.Question != "" {
			go run.Accept()
		}
	})
	if err := run.Start(context.Background()); err != nil {
		for _, s := range run.View().Steps {
			t.Logf("%d %s", s.Area, s.Text)
		}
		t.Fatalf("the task stopped: %v", err)
	}
	branch := "iflow/" + run.slug
	if on := git(repo, "symbolic-ref", "--short", "HEAD"); on != "main" {
		t.Errorf("the estate was left on %s", on)
	}
	if main := git(repo, "rev-parse", "main"); main != first {
		t.Errorf("the estate's main moved to %s before any merge", main)
	}
	if b, err := os.ReadFile(filepath.Join(repo, "greet.go")); err != nil || strings.Contains(string(b), "Shout") {
		t.Errorf("the estate holds the change unmerged: %q (%v)", b, err)
	}
	if got := git(bare, "show", branch+":greet.go"); !strings.Contains(got, "Shout") {
		t.Errorf("the change's branch lacks it: %q", got)
	}
	if len(pulls) != 1 {
		t.Errorf("pull requests asked for: %v", pulls)
	}
	var doc meta.Landing
	if ok, err := artifact.LoadJSON(run.View().Dir, artifact.Landing, &doc); !ok || err != nil || doc.Commit != git(repo, "rev-parse", branch) {
		t.Errorf("the landing says %+v (%v), not the branch's commit", doc, err)
	}
}

// A change whose ground moved during its execution is judged on the ground
// as it is now, merged with what moved it, as it would land: laying its
// whole files over the estate would undo the other change, and the
// estate's test of that change would fail on the change's account.
func TestAMovedChangeIsJudgedMerged(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	est := estate.NewLocal()
	other := "// Package greet greets.\npackage greet\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n"
	itsTest := "package greet\n\nimport (\n\t\"os\"\n\t\"strings\"\n\t\"testing\"\n)\n\nfunc TestTheGreeterIsSaid(t *testing.T) {\n\tb, _ := os.ReadFile(\"greet.go\")\n\tif !strings.HasPrefix(string(b), \"// Package greet greets.\") {\n\t\tt.Fatal(\"undone\")\n\t}\n}\n"
	cfg := Config{
		Model: stubModel{answer: spec},
		Executor: stubExecutor{files: map[string]string{
			"shout_test.go": "package greet\n\nimport \"testing\"\n\nfunc TestShout(t *testing.T) {\n\tif Shout(\"a\") != \"HELLO, A\" {\n\t\tt.Fatal()\n\t}\n}\n",
			"greet.go":      "package greet\n\nimport \"strings\"\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n\nfunc Shout(n string) string { return \"HELLO, \" + strings.ToUpper(n) }\n",
		}, meanwhile: func() {
			_ = os.WriteFile(filepath.Join(repo, "greet.go"), []byte(other), 0o644)
			_ = os.WriteFile(filepath.Join(repo, "said_test.go"), []byte(itsTest), 0o644)
		}},
		Estate: est, Gate: gate.New(est), Person: "a test",
	}
	var run *Run
	run = New(cfg, repo, "make it possible to shout the greeting", func() {
		if v := run.View(); v.Question != "" {
			go run.Accept()
		}
	})
	if err := run.Start(context.Background()); err != nil {
		for _, s := range run.View().Steps {
			t.Logf("%d %s", s.Area, s.Text)
		}
		t.Fatalf("the change was judged on ground that undid the other: %v", err)
	}
	if !strings.Contains(fmt.Sprint(run.View().Steps), "judged merged with what moved it") {
		t.Error("assurance does not say the change was judged merged")
	}
}
