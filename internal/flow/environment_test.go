package flow

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/igannytskyi/iflow/internal/estate"
	"github.com/igannytskyi/iflow/internal/language"
	"github.com/igannytskyi/iflow/internal/method/gate"
)

// The estate's tool is asked to run in the project and in a copy of it
// such as its agents work in, before a model is paid; where it does not
// run, which and where is said.
func TestTheEstatesToolIsFoundNotToRunBeforeAModelIsPaid(t *testing.T) {
	t.Parallel()
	repo := t.TempDir()
	r := &Run{repo: repo}
	runs := profile{Language: language.Language{Probe: []string{"sh", "-c", "true"}}}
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
	here := profile{Language: language.Language{Probe: []string{"sh", "-c", "test -f mise.toml || { echo no version is set; exit 1; }; test -f only-here || { echo not trusted here; exit 1; }"}}}
	why := r.environment(context.Background(), here)
	if !strings.Contains(why, "a copy of it, where its agents work") || !strings.Contains(why, "not trusted here") {
		t.Errorf("a tool that does not run in a copy was said: %q", why)
	}
	// A tool the language's commands call that is not installed is said
	// before anything is run.
	missing := profile{Language: language.Language{Name: "x test", Tools: []string{"sh", "iflow-no-such-tool"}}}
	if why := r.environment(context.Background(), missing); !strings.Contains(why, "iflow-no-such-tool, which the estate's x test calls, is not installed") {
		t.Errorf("a tool not installed was said: %q", why)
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
