package gate

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/igannytskyi/iflow/internal/machine"
	"github.com/igannytskyi/iflow/internal/method/ledger"
	"github.com/igannytskyi/iflow/internal/method/meta"
	"github.com/igannytskyi/iflow/internal/sandbox"
)

// The framework's own arbiters are its Go tests. Running them is one action,
// so that it can be done where a change lands and not only where a fixture
// may still agree with the world; passing notes it against exactly this
// framework, which R22 asks for before anything enters.

// ArbiterRun is what running the arbiters said.
type ArbiterRun struct {
	Passed bool
	Output string
}

// Module is the framework's module path, by which a copy of it is known
// wherever its packages lie.
const Module = "github.com/igannytskyi/iflow"

// IsFramework says whether root is a copy of this framework — its go.mod
// declares Module: a change to it is judged by its own arbiters, run
// against it as it now stands (R22).
func IsFramework(root string) bool {
	b, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return false
	}
	for line := range strings.Lines(string(b)) {
		if path, ok := strings.CutPrefix(strings.TrimSpace(line), "module "); ok {
			return strings.Trim(strings.TrimSpace(path), `"`) == Module
		}
	}
	return false
}

// Arbiters runs every test of the framework at home, for as long as
// within.
func Arbiters(ctx context.Context, home string, within time.Duration) (ArbiterRun, error) {
	// While they run, the gate says so rather than that they were never run.
	key := ArbitersKey(home)
	marker := arbitersRunning(home)
	ctx, cancel := context.WithTimeout(ctx, within)
	defer cancel()
	if err := os.MkdirAll(filepath.Dir(marker), 0o755); err == nil {
		_ = os.WriteFile(marker, []byte(runningNote(key, time.Now().Add(within))), 0o644)
		defer os.Remove(marker)
	}
	release, err := machine.Hold(ctx)
	if err != nil {
		return ArbiterRun{}, err
	}
	defer release()
	cmd := exec.CommandContext(ctx, "go", "test", "-count=1", "./...")
	cmd.Dir, cmd.Env = home, sandbox.Env()
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err = cmd.Run()
	if _, ok := err.(*exec.ExitError); err != nil && !ok {
		return ArbiterRun{}, err
	}
	run := ArbiterRun{Passed: err == nil, Output: out.String()}
	if run.Passed {
		if err := NoteVerified(home, key, "every arbiter passed against this framework"); err != nil {
			return run, err
		}
	}
	return run, nil
}

// arbitersRunning is the file that says the arbiters are being run now,
// and against which state of the framework.
func arbitersRunning(home string) string { return filepath.Join(home, ".estate", "arbiters.running") }

// ArbitersRunning reports whether the arbiters are being run now against
// the framework at home as it is: a run against this very state of it,
// whose bound has not yet passed.
func ArbitersRunning(home string) bool { return arbitersRunningAs(home, ArbitersKey(home)) }

// arbitersRunningAs is ArbitersRunning, against the framework's key as
// already known.
func arbitersRunningAs(home, key string) bool {
	b, err := os.ReadFile(arbitersRunning(home))
	if err != nil {
		return false
	}
	was, until, ok := readRunning(string(b))
	return ok && was == key && time.Now().Before(until)
}

// runningNote is what the file that says the arbiters are running holds:
// the framework's key, and the time by which the run will have ended.
func runningNote(key string, until time.Time) string {
	return key + "\n" + until.UTC().Format(time.RFC3339Nano) + "\n"
}

// readRunning reads a runningNote; false where it is not one.
func readRunning(note string) (key string, until time.Time, ok bool) {
	key, rest, ok := strings.Cut(note, "\n")
	if !ok {
		return "", time.Time{}, false
	}
	until, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(rest))
	return key, until, err == nil
}

// The packages whose source the gate reads of itself, by their import
// paths, so that where they lie in the module is never written down twice.
var (
	gatePackage   = reflect.TypeFor[Gate]().PkgPath()
	ledgerPackage = reflect.TypeFor[ledger.Ledger]().PkgPath()
)

// packageDir is where the package of the import path lies in the module.
func packageDir(path string) string {
	return filepath.FromSlash(strings.TrimPrefix(path, Module+"/"))
}

// Mutation is one rule broken on purpose, and whether an arbiter noticed.
type Mutation struct {
	Rule    string
	Noticed bool
}

// Mutate builds the gate's arbiters once per rule with that rule suppressed
// and runs them: a rule whose loss nothing notices is not being tested,
// whatever the arbiters claim. The demonstration is repeated now rather than
// believed about a run that has ended.
func Mutate(ctx context.Context, home string) ([]Mutation, error) {
	var out []Mutation
	for _, rule := range Rules() {
		cmd := exec.CommandContext(ctx, "go", "test", "-count=1",
			"-ldflags=-X "+gatePackage+".suppressed="+rule, "./"+filepath.ToSlash(packageDir(gatePackage))+"/")
		cmd.Dir, cmd.Env = home, sandbox.Env()
		err := cmd.Run()
		if _, ok := err.(*exec.ExitError); err != nil && !ok {
			return out, err
		}
		out = append(out, Mutation{Rule: rule, Noticed: err != nil})
	}
	return out, nil
}

var (
	quotedString = regexp.MustCompile("\"((?:[^\"\\\\]|\\\\.)*)\"")
	headerLine   = regexp.MustCompile(`(?m)^\|(.*)\|\s*$\n^\|[-:| ]+\|\s*$`)
	codeCell     = regexp.MustCompile("`([A-Za-z0-9-]+)`")
)

// Unused is every template column the gate reads nowhere and every code the
// conventions define and it validates nowhere. It does not call them
// ceremony — most exist for a person — but it makes the question askable.
func Unused(home string) (columns map[string][]string, codes []string, err error) {
	read := map[string]bool{}
	sources, _ := filepath.Glob(filepath.Join(home, packageDir(gatePackage), "*.go"))
	owed, _ := filepath.Glob(filepath.Join(home, packageDir(ledgerPackage), "*.go"))
	sources = append(sources, owed...)
	for _, f := range sources {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, nil, err
		}
		for _, m := range quotedString.FindAllStringSubmatch(string(b), -1) {
			read[m[1]] = true
		}
	}
	columns = map[string][]string{}
	templates, _ := filepath.Glob(filepath.Join(home, "docs", "templates", "*.md"))
	for _, f := range templates {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, nil, err
		}
		for _, m := range headerLine.FindAllStringSubmatch(string(b), -1) {
			for c := range strings.SplitSeq(m[1], "|") {
				if c = strings.TrimSpace(c); c != "" && c != "#" && !read[c] {
					columns[c] = append(columns[c], filepath.Base(f))
				}
			}
		}
	}
	checked := map[string]bool{}
	for _, values := range meta.Codes {
		for _, v := range values {
			checked[v] = true
		}
	}
	b, err := os.ReadFile(filepath.Join(home, "docs", "method", "conventions.md"))
	if err != nil {
		return nil, nil, err
	}
	seen := map[string]bool{}
	for line := range strings.SplitSeq(string(b), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "|") {
			continue
		}
		for _, m := range codeCell.FindAllStringSubmatch(line, -1) {
			c := m[1]
			lowerHyphen := c == strings.ToLower(c) && strings.Contains(c, "-")
			if (lowerHyphen || c == "yes" || c == "no" || c == "unknown") && !checked[c] && !seen[c] {
				seen[c] = true
				codes = append(codes, c)
			}
		}
	}
	slices.Sort(codes)
	return columns, codes, nil
}
