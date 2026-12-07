package flow

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/igannytskyi/iflow/internal/estate"
	"github.com/igannytskyi/iflow/internal/github"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/method/gate"
	"github.com/igannytskyi/iflow/internal/method/meta"
)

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

// One change at a time enters an estate: a second waits while the first
// holds it, and takes it once the first lets it go — or gives up when its
// run is stopped.
func TestOneChangeAtATimeEntersTheEstate(t *testing.T) {
	repo := t.TempDir()
	first, second := New(Config{}, repo, "one", func() {}), New(Config{}, repo, "two", func() {})
	release, err := first.hold(context.Background(), 6)
	if err != nil {
		t.Fatal(err)
	}

	stopped, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := second.hold(stopped, 6); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("a run stopped while it waited: %v", err)
	}

	got := make(chan func(), 1)
	go func() {
		r, err := second.hold(context.Background(), 6)
		if err != nil {
			t.Error(err)
		}
		got <- r
	}()
	select {
	case <-got:
		t.Fatal("a second change entered while the first held the estate")
	case <-time.After(100 * time.Millisecond):
	}
	release()
	select {
	case r := <-got:
		r()
	case <-time.After(5 * time.Second):
		t.Fatal("the second change never entered once the first let go")
	}
	if steps := second.View().Steps; len(steps) == 0 || !strings.Contains(steps[0].Text, "waits for it") {
		t.Errorf("the second did not say it waited: %+v", steps)
	}
}

// A change that landed and could not be offered for review — the token
// could not push, say — is resumed only to offer it: its commit is pushed
// to its branch and the pull request opened, and nothing is carried again.
func TestALandingNotOfferedIsOfferedWhenResumed(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	bare, repo := t.TempDir(), t.TempDir()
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
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(repo, "add", ".")
	git(repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "--quiet", "-m", "first")
	git(repo, "push", "--quiet", "origin", "main")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "--quiet", "-am", "Greet the person")
	commit := git(repo, "rev-parse", "HEAD")

	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /user":
			w.Write([]byte(`{"id": 7, "login": "ada"}`))
		case "POST /repos/acme/tool/pulls":
			w.WriteHeader(http.StatusCreated)
			w.Write([]byte(`{"html_url": "https://github.com/acme/tool/pull/1"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()

	dir := filepath.Join(repo, "changes", "greet")
	if err := artifact.Save(dir, artifact.Intent, meta.Intent{Schema: meta.SchemaVersion, ID: "INT-001", Name: "greet", Statement: "Greet the person", Status: meta.Open}); err != nil {
		t.Fatal(err)
	}
	landed := meta.Landing{Schema: meta.SchemaVersion, Name: "greet", Commit: commit,
		Entries: []meta.Entry{{Order: 1, Unit: "WU-001-01", VerdictState: "settled", StillValid: "yes", EnteredAt: "2026-12-06", Invalidated: "nothing"}}}
	if err := artifact.Save(dir, artifact.Landing, landed); err != nil {
		t.Fatal(err)
	}
	cfg := Config{GitHub: &github.Client{Token: "t", API: api.URL}, Person: "a test"}
	run, err := Resume(cfg, repo, dir, func() {})
	if err != nil {
		t.Fatal(err)
	}
	if err := run.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := git(bare, "show", "iflow/greet:a.txt"); got != "two" {
		t.Errorf("the branch holds %q, not what the landing's commit %s made", got, commit)
	}
	var doc meta.Landing
	if ok, err := artifact.LoadJSON(dir, artifact.Landing, &doc); !ok || err != nil || doc.PullRequest != "https://github.com/acme/tool/pull/1" {
		t.Fatalf("the landing says %+v (%v)", doc, err)
	}
	if _, err := Resume(cfg, repo, dir, func() {}); err == nil {
		t.Error("a change offered already is resumed again")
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

// A resumed change is carried on the estate as its origin holds it, as a
// new one is: what was merged there while it waited is under it.
func TestAResumedRunIsBroughtUpToOrigin(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	bare, repo, other := t.TempDir(), t.TempDir(), t.TempDir()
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
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(repo, "add", ".")
	git(repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "--quiet", "-m", "first")
	git(repo, "push", "--quiet", "origin", "main")
	// The fix the change waits for is merged on GitHub while it waits.
	git(other, "clone", "--quiet", bare, ".")
	if err := os.WriteFile(filepath.Join(other, "a.txt"), []byte("fixed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(other, "-c", "user.name=o", "-c", "user.email=o@o", "commit", "--quiet", "-am", "the fix")
	git(other, "push", "--quiet", "origin", "main")

	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method+" "+r.URL.Path == "GET /user" {
			w.Write([]byte(`{"id": 7, "login": "ada"}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer api.Close()
	dir := filepath.Join(repo, "changes", "greet")
	if err := artifact.Save(dir, artifact.Intent, meta.Intent{Schema: meta.SchemaVersion, ID: "INT-001", Name: "greet", Statement: "Greet the person", Status: meta.Open}); err != nil {
		t.Fatal(err)
	}
	// A model with no credit left: the run stops before spending, after the
	// estate is brought up.
	run, err := Resume(Config{Model: unready{}, GitHub: &github.Client{Token: "t", API: api.URL}, Person: "a test"}, repo, dir, func() {})
	if err != nil {
		t.Fatal(err)
	}
	_ = run.Start(context.Background())
	if head, fixed := git(repo, "rev-parse", "HEAD"), git(bare, "rev-parse", "main"); head != fixed {
		t.Errorf("the resumed run was carried on %s, not origin's %s", head, fixed)
	}
}
