package flow

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// A code unit that cannot pass the tests written before it may say they
// are wrong; it is not taken at its word. An arbiter who wrote neither the
// tests nor the code holds its claim against the criteria the tests judge:
// where the tests ask for what no code can give, they are mended as it
// finds; where they stand, the code is carried again, told so. One round of
// it, in place of tests rewritten on the code's say-so or a stop.

// disputeSystem is what the arbiter of a dispute over tests is told.
const disputeSystem = `You arbitrate between the tests of a change, written first from its acceptance criteria, and the code that had to pass them and says it cannot. You wrote neither. Hold the code's claim against the criteria the tests judge, and decide whether the tests stand.

A test is wrong — a blocking finding, naming the test and what to change in it — where it:
- asserts what its criterion leaves open: a helper's name, a private field, an internal order of calls, a message's exact wording the criterion does not fix, so that a correct implementation fails it;
- cannot pass whatever the code does: it calls what neither exists nor is promised by the contract, sets up a state that fails before any code runs, or contradicts another test or the criterion itself;
- judges something its criterion does not ask for.

A test that asserts the outcome its criterion states, through what a person or a caller uses, stands — however hard the code finds it. Then the verdict is "sufficient" with no blocking finding, and a finding of severity "major" tells the code what the test asks of it, so that it can pass it.

` + reviewForm

// settleDispute asks the arbiter about a code unit's claim that the tests of
// the tests unit t are wrong: whether they stand, and what it found — the
// mends for the tests where they do not, what they ask of the code where
// they do.
func (r *Run) settleDispute(ctx context.Context, t, code int, claim string) (stand bool, found string, err error) {
	tu := r.units[t]
	var b strings.Builder
	b.WriteString("# The criteria the tests judge\n\n")
	for i, c := range r.spec.Criteria {
		if id := r.id("CR", i+1); slices.Contains(tu.criteria, id) {
			fmt.Fprintf(&b, "- %s: %s — when %s, then %s\n", id, c.Criterion, c.When, c.Then)
		}
	}
	fmt.Fprintf(&b, "\n# What %s, the code, says of them\n\n%s\n", r.units[code].id, claim)
	r.mu.Lock()
	files := r.cands[tu.id]
	r.mu.Unlock()
	for _, f := range tu.scope {
		if f == LedgerFile {
			continue
		}
		src, err := os.ReadFile(filepath.Join(files, filepath.FromSlash(f)))
		if err != nil {
			continue // a file of its scope it did not write
		}
		fmt.Fprintf(&b, "\n# %s, as %s wrote it\n\n```\n%s\n```\n", f, tu.id, src)
	}
	v, err := r.reviewed(ctx, r.cfg.reviewer(), 4, "dispute over "+tu.id+"'s tests", disputeSystem, b.String(), 1)
	if err != nil {
		return false, "", err
	}
	if v.sufficient() {
		var why strings.Builder
		for _, f := range v.Findings {
			fmt.Fprintf(&why, "- %s: %s", f.Where, f.Finding)
			if f.Suggestion != "" {
				why.WriteString(" — " + f.Suggestion)
			}
			why.WriteString("\n")
		}
		return true, why.String(), nil
	}
	return false, v.blocking(), nil
}
