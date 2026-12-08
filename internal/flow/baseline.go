package flow

import (
	"context"
	"os"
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

// before is the tests that failed in a copy of what a unit was handed,
// before its edits, found once, when first asked.
type before struct {
	once   sync.Once
	failed map[string]bool
	ran    bool
	run    func() testRun
}

// get is the tests that failed before the unit's edits, and whether the
// run was reported to say.
func (b *before) get() (map[string]bool, bool) {
	b.once.Do(func() {
		t := b.run()
		if !t.Reported || t.Unbuilt != "" {
			return
		}
		b.ran, b.failed = true, map[string]bool{}
		for _, n := range t.failing() {
			b.failed[n] = true
		}
	})
	return b.failed, b.ran
}

// excusing is a judge of a unit's check that holds as passing a check that
// failed only on tests that failed before the unit's edits — never on one
// of the change's own (own, by top-level name). after is the report of the
// same tests as the unit left them; said is told what was excused.
func excusing(after func() testRun, own map[string]bool, pre *before, said func(string)) func(bool, string) (bool, string) {
	return func(passed bool, _ string) (bool, string) {
		if passed {
			return true, ""
		}
		t := after()
		if !t.Reported || t.Unbuilt != "" {
			return false, ""
		}
		names := t.failing()
		if len(names) == 0 {
			return false, "" // the check failed, and no test did: it is the unit's to read
		}
		for _, n := range names {
			if top, _, _ := strings.Cut(n, "/"); own[top] {
				return false, ""
			}
		}
		failed, ran := pre.get()
		if !ran {
			return false, ""
		}
		for _, n := range names {
			if !failed[n] {
				return false, ""
			}
		}
		said(strings.Join(names, ", "))
		return true, ""
	}
}

// beforeEdits runs every test of the packages paths are in on a fresh copy
// of the estate with overlays laid on it — what the unit was handed —
// within the time a check has.
func beforeEdits(ctx context.Context, repo string, overlays []string, prof profile, paths []string, within time.Duration) testRun {
	dir, err := harness.Snapshot(repo, overlays...)
	if err != nil {
		return testRun{Why: "no copy of what the unit was handed: " + err.Error()}
	}
	defer os.RemoveAll(dir)
	ctx, cancel := context.WithTimeout(ctx, within)
	defer cancel()
	return runAll(ctx, dir, prof, paths)
}
