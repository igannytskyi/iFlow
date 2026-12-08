package flow

import (
	"context"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/igannytskyi/iflow/internal/agent/harness"
)

// What a unit's check fails on before its agent has edited anything is not
// the unit's to mend: an estate test that fails in a copy of the estate —
// one reading the git history a copy lacks, seen five times on the server
// on 12-06–12-07 — would otherwise stop every unit that runs it. The check
// is run once more on a fresh copy of what the unit was handed, the first
// time it fails only on tests none of the change's tests units wrote; the
// failures found there too are the estate's, and a unit failing nothing
// else is done.

// before is the tests a unit's check fails on in a copy of what the unit
// was handed, found once, when first asked.
type before struct {
	once   sync.Once
	failed map[string]bool
	ran    bool
	run    func() (out string, ran bool)
	names  func(out string) []string
}

// get is the tests that failed before the unit's edits, and whether the
// check could be run to say.
func (b *before) get() (map[string]bool, bool) {
	b.once.Do(func() {
		out, ran := b.run()
		if !ran {
			return
		}
		b.ran, b.failed = true, map[string]bool{}
		for _, n := range b.names(out) {
			b.failed[n] = true
		}
	})
	return b.failed, b.ran
}

// failedTests is every test l's runner says failed in out.
func failedTests(l language, out string) []string {
	var names []string
	for _, m := range l.failed.FindAllStringSubmatch(out, -1) {
		names = append(names, m[1])
	}
	return names
}

// excusing is a judge of a unit's check that holds as passing a check that
// failed only on tests that failed before the unit's edits — never on one
// of the change's own (own, by top-level name), nor where the runner could
// not run its tests at all. said is told what was excused.
func excusing(l language, own map[string]bool, pre *before, said func(string)) func(bool, string) (bool, string) {
	return func(passed bool, out string) (bool, string) {
		if passed {
			return true, ""
		}
		names := failedTests(l, out)
		if len(names) == 0 || l.broken.MatchString(out) {
			return false, ""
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

// beforeEdits runs check, a command resolved for the workspace ws, on a
// fresh copy of the estate with overlays laid on it — what the unit was
// handed — within the time a check has; whether it ran to an end, passed
// or not, is said.
func beforeEdits(ctx context.Context, repo string, overlays []string, ws string, check []string, within time.Duration) (string, bool) {
	dir, err := harness.Snapshot(repo, overlays...)
	if err != nil {
		return "", false
	}
	defer os.RemoveAll(dir)
	cmd := make([]string, len(check))
	for i, a := range check {
		cmd[i] = strings.Replace(a, ws, dir, 1)
	}
	ctx, cancel := context.WithTimeout(ctx, within)
	defer cancel()
	_, out, _ := runIn(ctx, dir, cmd)
	return out, ctx.Err() == nil
}
