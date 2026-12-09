package flow

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/igannytskyi/iflow/internal/estate"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/method/gate"
	"github.com/igannytskyi/iflow/internal/tuning"
)

// Admission names every other change in flight whose scope meets this one's.
func TestAdmissionNamesChangesInFlight(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	in := filepath.Join(repo, "changes", "louder")
	if err := os.MkdirAll(in, 0o755); err != nil {
		t.Fatal(err)
	}
	other := artifact.SpecDoc{Name: "louder", ID: "SPEC-009", Intent: "INT-009", Class: "C3", Included: []string{"greet.go"},
		Criteria: []artifact.CriterionRow{{ID: "CR-009-01", Criterion: "c", When: "w", Then: "t", Plan: "not-required", Procedure: "machine", Evidence: "test-run"}}}
	if err := artifact.Write(in, artifact.Specification, other.Markdown()); err != nil {
		t.Fatal(err)
	}
	est := estate.NewLocal()
	cfg := Config{Model: stubModel{answer: spec}, Executor: stubExecutor{files: map[string]string{
		"shout_test.go": "package greet\n\nimport \"testing\"\n\nfunc TestShout(t *testing.T) {\n\tif Shout(\"a\") != \"HELLO, A\" {\n\t\tt.Fatal()\n\t}\n}\n",
		"greet.go":      "package greet\n\nimport \"strings\"\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n\nfunc Shout(n string) string { return strings.ToUpper(Greet(n)) }\n",
	}}, Estate: est, Gate: gate.New(est), Person: "a test"}
	var run *Run
	run = New(cfg, repo, "shout", func() {
		if v := run.View(); v.Question != "" {
			go run.Accept()
		}
	})
	_ = run.Start(context.Background())
	b, _ := os.ReadFile(filepath.Join(run.View().Dir, "03-admission.md"))
	if !strings.Contains(string(b), "louder") || !strings.Contains(string(b), "greet.go") {
		t.Errorf("admission does not name the change in flight on the same ground:\n%s", b)
	}
}

// A change admitted while another one, admitted first and carried now,
// changes its files waits for that one, and goes on once it stops.
func TestAdmissionWaitsForAChangeAhead(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	in := filepath.Join(repo, "changes", "louder")
	if err := os.MkdirAll(in, 0o755); err != nil {
		t.Fatal(err)
	}
	other := artifact.SpecDoc{Name: "louder", ID: "SPEC-009", Intent: "INT-009", Class: "C3", Included: []string{"greet.go"},
		Criteria: []artifact.CriterionRow{{ID: "CR-009-01", Criterion: "c", When: "w", Then: "t", Plan: "not-required", Procedure: "machine", Evidence: "test-run"}}}
	if err := artifact.Write(in, artifact.Specification, other.Markdown()); err != nil {
		t.Fatal(err)
	}
	if err := artifact.Write(in, artifact.Admission, "# Admission\n\nAdmitted.\n"); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(in, artifact.RunningFile)
	if err := os.WriteFile(marker, []byte(strconv.Itoa(os.Getpid())), 0o644); err != nil {
		t.Fatal(err)
	}
	est := estate.NewLocal()
	cfg := Config{Model: stubModel{answer: spec}, Executor: stubExecutor{files: map[string]string{
		"shout_test.go": "package greet\n\nimport \"testing\"\n\nfunc TestShout(t *testing.T) {\n\tif Shout(\"a\") != \"HELLO, A\" {\n\t\tt.Fatal()\n\t}\n}\n",
		"greet.go":      "package greet\n\nimport \"strings\"\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n\nfunc Shout(n string) string { return strings.ToUpper(Greet(n)) }\n",
	}}, Estate: est, Gate: gate.New(est), Person: "a test"}
	cfg.Bounds.Flow.AheadLooked = tuning.Duration(10 * time.Millisecond)
	var run *Run
	var once sync.Once
	waited := false
	run = New(cfg, repo, "shout", func() {
		v := run.View()
		for _, s := range v.Steps {
			if strings.Contains(s.Text, "waits for louder") {
				once.Do(func() {
					waited = true
					_ = os.Remove(marker)
				})
			}
		}
		if v.Question != "" {
			go run.Accept()
		}
	})
	if err := run.Start(context.Background()); err != nil {
		t.Fatalf("did not go on once the change ahead stopped: %v", err)
	}
	if !waited {
		t.Error("admitted beside a change carried now on the same files, without waiting for it")
	}
}
