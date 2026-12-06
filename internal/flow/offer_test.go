package flow

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/igannytskyi/iflow/internal/github"
	"github.com/igannytskyi/iflow/internal/method/artifact"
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
	if c := r.commit(context.Background(), meta.Landing{Schema: meta.SchemaVersion, Name: "greet"}, []string{"a.txt"}); c != "" {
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
