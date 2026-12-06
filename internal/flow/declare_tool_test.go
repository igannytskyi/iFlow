package flow

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/igannytskyi/iflow/internal/agent/harness"
	"github.com/igannytskyi/iflow/internal/estate"
	"github.com/igannytskyi/iflow/internal/method/gate"
	"github.com/igannytskyi/iflow/internal/method/meta"
)

// declaringAt is a Run over the estate's fixture and a fresh working copy
// holding one valid Go source and a unit that provides one function in it.
// What the build runs is the test's to fake; everything else is the estate's.
func declaringAt(t *testing.T) (*Run, string, unit) {
	t.Helper()
	repo := estateFixture(t)
	est := estate.NewLocal()
	run := New(Config{Estate: est, Gate: gate.New(est), Person: "a test"}, repo, "declare the total in Go", func() {})
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "shop.go"), []byte("package shop\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	u := unit{id: "u1", provides: []meta.Provision{
		{File: "shop.go", Name: "Total", Kind: meta.Function, Signature: "func Total() int"},
	}}
	return run, ws, u
}

// supplies writes ws/go as the executable the build runs.
func supplies(t *testing.T, ws, script string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(ws, "go"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

// A project that supplies its own Go has that Go run, not the test process's:
// the declarations are written, the project's tool is what ran, and the change
// reaches admission with its plan.
func TestDeclarationsRunWithTheProjectsOwnGo(t *testing.T) {
	t.Parallel()
	run, ws, u := declaringAt(t)
	supplies(t, ws, `#!/bin/sh
: > "${0%/*}/tool-ran"
exit 0
`)
	prof := profile{language: language{build: []string{"go", "build", "./..."}}}
	got, err := run.declareContract(context.Background(), ws, u, prof, true)
	if err != nil {
		t.Fatalf("the contract was not declared: %v", err)
	}
	if _, err := os.Stat(filepath.Join(ws, "tool-ran")); err != nil {
		t.Errorf("the project's own go was not run: %v", err)
	}
	src, err := os.ReadFile(filepath.Join(ws, "shop.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), "func Total()") {
		t.Errorf("the declaration was not written:\n%s", src)
	}
	if reflect.DeepEqual(got, harness.Result{}) {
		t.Errorf("the change did not reach admission with a result")
	}
}

// A tool that cannot be run stops the change as it stands: it is not the
// plan's, and so is not sent back to the planner.
func TestAToolThatCannotBeRunIsNotSentBackToThePlanner(t *testing.T) {
	t.Parallel()
	run, ws, u := declaringAt(t)
	prof := profile{language: language{build: []string{"iflow-no-such-go-tool", "build", "./..."}}}
	_, err := run.declareContract(context.Background(), ws, u, prof, true)
	if err == nil {
		t.Fatal("a tool that cannot be run did not stop the change")
	}
	var sb *sentBack
	if errors.As(err, &sb) {
		t.Errorf("a tool that cannot be run was sent back to the planner: %v", err)
	}
}

// The stop names the tool that could not be run, and blames neither the plan
// nor the planner.
func TestAToolThatCannotBeRunIsNamedAndBlamesNoPlan(t *testing.T) {
	t.Parallel()
	run, ws, u := declaringAt(t)
	prof := profile{language: language{build: []string{"iflow-no-such-go-tool", "build", "./..."}}}
	_, err := run.declareContract(context.Background(), ws, u, prof, true)
	if err == nil {
		t.Fatal("a tool that cannot be run did not stop the change")
	}
	said := err.Error()
	if !strings.Contains(said, "iflow-no-such-go-tool") {
		t.Errorf("the stop does not name the tool that could not be run: %q", said)
	}
	if strings.Contains(said, "plan") {
		t.Errorf("the stop blames the plan: %q", said)
	}
	if strings.Contains(said, "planner") {
		t.Errorf("the stop blames the planner: %q", said)
	}
}

// A tool that runs and refuses the declarations is the plan's, and is sent
// back to the planner to be mended as it is now.
func TestAToolThatRunsAndRefusesIsSentBack(t *testing.T) {
	t.Parallel()
	run, ws, u := declaringAt(t)
	supplies(t, ws, `#!/bin/sh
exit 1
`)
	prof := profile{language: language{build: []string{"go", "build", "./..."}}}
	_, err := run.declareContract(context.Background(), ws, u, prof, true)
	if err == nil {
		t.Fatal("a tool that ran and refused did not stop the change")
	}
	var sb *sentBack
	if !errors.As(err, &sb) {
		t.Fatalf("a tool that ran and refused was not sent back: %v", err)
	}
	if sb.area != 2 {
		t.Errorf("a tool that ran and refused was sent back to area %d, not to the plan", sb.area)
	}
}
