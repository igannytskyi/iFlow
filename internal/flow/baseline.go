package flow

import (
	"context"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/igannytskyi/iflow/internal/agent/harness"
)

// Whose a failure is, is decided by what changed: a test that fails after
// a unit's edits and failed before them, on a fresh copy of what the unit
// was handed, is the estate's, never a reason the unit is not done. Both
// are read from the runner's report for machines, test by test; a run the
// runner does not report, or whose tests did not build, excuses nothing.

// before is which tests failed in a copy of what a unit was handed, before
// its edits: each test is run there once, when it is first asked of.
type before struct {
	mu     sync.Mutex
	failed map[string]bool // by the test's top-level name, for those run
	run    func(names []string) testRun
}

// allFailed is whether every one of names, top-level tests, failed before
// the edits. One that is not there failed nothing: it is not the estate's.
func (b *before) allFailed(names []string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	var ask []string
	for _, n := range names {
		if _, known := b.failed[n]; !known {
			ask = append(ask, n)
		}
	}
	if len(ask) > 0 {
		t := b.run(ask)
		if !t.Reported || t.Unbuilt != "" {
			return false
		}
		if b.failed == nil {
			b.failed = map[string]bool{}
		}
		for _, n := range ask {
			o, ran := t.Results[n]
			b.failed[n] = ran && !o.Passed && !o.Skipped
		}
	}
	for _, n := range names {
		if !b.failed[n] {
			return false
		}
	}
	return true
}

// excusing is a judge of a unit's check that holds as passing a check that
// failed only on tests that failed before the unit's edits — never on one
// of the change's own (own, by top-level name). after is the report of the
// same tests as the unit left them; said is told what was excused.
func excusing(after func() testRun, own func(test string) bool, pre *before, said func(string)) func(bool, string) (bool, string) {
	return func(passed bool, _ string) (bool, string) {
		if passed {
			return true, ""
		}
		t := after()
		if !t.Reported || t.Unbuilt != "" {
			return false, ""
		}
		var names []string // the top-level tests that failed
		for _, n := range t.failing() {
			top, _, _ := strings.Cut(n, "/")
			if own(top) {
				return false, ""
			}
			if !slices.Contains(names, top) {
				names = append(names, top)
			}
		}
		if len(names) == 0 {
			return false, "" // the check failed, and no test did: it is the unit's to read
		}
		if !pre.allFailed(names) {
			return false, ""
		}
		said(strings.Join(names, ", "))
		return true, ""
	}
}

// beforeEdits runs the tests named on a fresh copy of the estate with
// overlays laid on it — what the unit was handed — within the time a check
// has: those alone, not their packages, which may take minutes.
func beforeEdits(ctx context.Context, repo string, overlays []string, prof profile, names []string, within time.Duration) testRun {
	dir, err := harness.Snapshot(repo, overlays...)
	if err != nil {
		return testRun{Why: "no copy of what the unit was handed: " + err.Error()}
	}
	defer os.RemoveAll(dir)
	ctx, cancel := context.WithTimeout(ctx, within)
	defer cancel()
	return runTests(ctx, dir, prof, names)
}
