package flow

import (
	"context"
	"os/exec"
	"strings"
	"testing"

	"github.com/igannytskyi/iflow/internal/github"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/method/meta"
)

// A landing that cannot be offered for review stands, and says why it was
// not offered: silence is the one unacceptable result.
func TestALandingNotOfferedSaysWhy(t *testing.T) {
	repo, dir := t.TempDir(), t.TempDir()
	if out, err := exec.Command("git", "init", "--quiet", repo).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	r := New(Config{GitHub: &github.Client{Token: "t", API: "http://127.0.0.1:0"}}, repo, "Greet the person", func() {})
	r.dir, r.slug, r.n = dir, "greet", 1
	r.offer(context.Background(), meta.Landing{Schema: meta.SchemaVersion, Name: "greet"}, []string{"a.txt"})
	cs, err := artifact.ReadRecord(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 1 || !strings.Contains(cs[0].Note, "not offered for review: the repository has no origin") {
		t.Errorf("recorded %+v", cs)
	}
	if !strings.Contains(r.View().Steps[len(r.View().Steps)-1].Text, "could not be offered") {
		t.Errorf("said %+v", r.View().Steps)
	}
}
