package flow

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/igannytskyi/iflow/internal/estate"
	"github.com/igannytskyi/iflow/internal/method/gate"
	"github.com/igannytskyi/iflow/internal/method/meta"
)

// A go that cannot run where goimports runs it — mise's shim knowing no
// version outside a project it trusts, as on the server on 12-06 — is the
// tool's failure: declarations that are Go are not said not to be Go, and
// the planner is not asked to mend them.
func TestGoimportsThatCannotRunIsTheToolsFault(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "go"), []byte("#!/bin/sh\necho 'mise ERROR No version is set for shim: go' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	dir := t.TempDir()
	for f, body := range map[string]string{"go.mod": "module example.com/shop\n\ngo 1.22\n", "shop.go": "package shop\n"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	provided := []meta.Provision{{File: "feed.go", Name: "Parse", Kind: meta.Function, Signature: "func Parse(n *yaml.Node) error"}}
	_, err := goDeclare(filepath.Join(dir, "feed.go"), []byte("package shop\n"), provided)
	var tf *toolFault
	if !errors.As(err, &tf) {
		t.Fatalf("a go that cannot run was said: %v", err)
	}
	if strings.Contains(err.Error(), "it is not Go") || !strings.Contains(err.Error(), "goimports") {
		t.Errorf("the fault does not name the tool, or blames the declarations: %v", err)
	}
	// At planning, it is kept as the environment's, for the planning to stop
	// on rather than send the plan back.
	r := &Run{repo: dir}
	if why := r.undeclarable([]unit{{id: "WU-001-01", provides: provided}}); why == "" || r.envFault == nil {
		t.Errorf("planning did not keep the tool's fault: %q", why)
	}
}

// The estate's tool is asked to run in the project and in a copy of it
// such as its agents work in, before a model is paid; where it does not
// run, which and where is said.
func TestTheEstatesToolIsFoundNotToRunBeforeAModelIsPaid(t *testing.T) {
	t.Parallel()
	repo := t.TempDir()
	r := &Run{repo: repo}
	runs := profile{language: language{probe: []string{"sh", "-c", "true"}}}
	if why := r.environment(context.Background(), runs); why != "" {
		t.Fatalf("a tool that runs was said not to: %s", why)
	}
	// It runs only where the project's own file is: in the project, and
	// not in a copy, which carries the tool managers' files alone.
	if err := os.WriteFile(filepath.Join(repo, "only-here"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "mise.toml"), []byte("[tools]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	here := profile{language: language{probe: []string{"sh", "-c", "test -f mise.toml || { echo no version is set; exit 1; }; test -f only-here || { echo not trusted here; exit 1; }"}}}
	why := r.environment(context.Background(), here)
	if !strings.Contains(why, "a copy of it, where its agents work") || !strings.Contains(why, "not trusted here") {
		t.Errorf("a tool that does not run in a copy was said: %q", why)
	}
}

// unready is a model that cannot be used: its account has no credit.
type unready struct{ stubModel }

func (unready) Ready(context.Context) error { return errors.New("no credit left") }

// A run carried with a model that cannot be used stops before anything is
// spent, saying it is the environment's to mend.
func TestARunWithAModelThatCannotBeUsedStopsBeforeSpending(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	est := estate.NewLocal()
	var prompts []string
	cfg := Config{Model: unready{stubModel{spec, &prompts}}, Executor: stubExecutor{}, Estate: est, Gate: gate.New(est), Person: "a test"}
	run := New(cfg, repo, "make it possible to shout the greeting", func() {})
	err := run.Start(context.Background())
	if err == nil || !strings.Contains(err.Error(), "the environment's to mend") || !strings.Contains(err.Error(), "no credit left") {
		t.Fatalf("ended %v", err)
	}
	if len(prompts) > 0 {
		t.Errorf("the model was asked %d time(s)", len(prompts))
	}
}
