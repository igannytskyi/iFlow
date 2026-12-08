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

	"github.com/igannytskyi/iflow/internal/github"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/method/meta"
)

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
