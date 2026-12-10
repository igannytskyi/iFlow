package flow

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/igannytskyi/iflow/internal/language"
	"github.com/igannytskyi/iflow/internal/method/meta"
)

// LedgerFile is where a unit states its part of the test ledger, in
// the copy it works in: for each test it wrote, its name, its file and the
// criterion it judges. It is read and checked by the framework, kept in the
// execution document, and never lands.
const LedgerFile = "iflow-tests.json"

// ledgerEntry is one line of a unit's ledger, as it writes it.
type ledgerEntry struct {
	Test      string `json:"test"`
	File      string `json:"file"`
	Criterion string `json:"criterion"`
}

// ledgerAsk is what a unit is told of the ledger it writes.
func ledgerAsk(u unit) string {
	return "\n\n## The test ledger\n\nWhen your tests are written, write `" + LedgerFile + "` at the root of the repository: a JSON array with one object for every test you wrote, " +
		`{"test": its name as the test runner names it, "file": the file it is in, "criterion": the one criterion it judges}. ` +
		"The criteria are " + strings.Join(u.criteria, ", ") + "; each has at least one test, and every test judges one of them. " +
		"A test a file of yours held before the change is the repository's and judges what it judged: leave it out of the ledger, unless you changed it to judge one of these criteria. " +
		"The framework holds the ledger to what you wrote: a test not in it, or in it and not in its file, keeps the unit from being done. It is how every later step knows which test judges what; it is not part of the change.\n\n" +
		"Write the tests and the ledger first, then call `tests_written`, before any code: the tests must fail on the repository as it stood, and a reviewer who wrote neither holds each to its criterion by this rule — mend what is found, and call it again.\n\n" + testsRule
}

// readLedger is a unit's ledger as it left it in ws, checked against
// what it wrote: the records, or every way it does not hold.
func (r *Run) readLedger(ws string, u unit) ([]meta.TestRecord, []string) {
	b, err := os.ReadFile(filepath.Join(ws, LedgerFile))
	if err != nil {
		return nil, []string{"there is no " + LedgerFile + ": write it, one object for every test you wrote"}
	}
	var entries []ledgerEntry
	if err := json.Unmarshal(b, &entries); err != nil {
		return nil, []string{LedgerFile + " is not a JSON array of {test, file, criterion}: " + err.Error()}
	}
	return ledgerOf(ws, r.repo, u, entries)
}

// ledgerOf is entries, a unit's ledger, held to what the unit wrote
// in ws: each test declared, as its language declares a test, in a file of
// the unit's; each criterion one of the unit's; every test the unit's files
// declare in it, once, but those the file held in estate before the change,
// which are the estate's and judge what they judged — the unit lists one
// only where it changed it to judge a criterion; every criterion of the
// unit judged by one at least. An empty estate had no tests.
func ledgerOf(ws, estate string, u unit, entries []ledgerEntry) ([]meta.TestRecord, []string) {
	var breaks []string
	declared := map[string][]string{} // file → the tests it declares
	had := map[[2]string]bool{}       // file, test → the estate had it
	for _, f := range u.scope {
		src, err := os.ReadFile(filepath.Join(ws, filepath.FromSlash(f)))
		if err != nil {
			continue // a file of the scope not written: no tests of it
		}
		declared[f] = language.TestsDeclared(f, src)
		if estate == "" {
			continue
		}
		if was, err := os.ReadFile(filepath.Join(estate, filepath.FromSlash(f))); err == nil {
			for _, t := range language.TestsDeclared(f, was) {
				had[[2]string{f, t}] = true
			}
		}
	}
	seen := map[[2]string]bool{}
	judged := map[string]bool{}
	var out []meta.TestRecord
	for _, e := range entries {
		e.File = path.Clean(filepath.ToSlash(strings.TrimSpace(e.File)))
		e.Test, e.Criterion = strings.TrimSpace(e.Test), strings.TrimSpace(e.Criterion)
		e.Test = byDeclaredName(e.Test, declared[e.File])
		key := [2]string{e.File, e.Test}
		switch {
		case !slices.Contains(u.scope, e.File):
			breaks = append(breaks, fmt.Sprintf("%s is said to be in %s, which is not a file this unit writes (%s)", e.Test, e.File, strings.Join(u.scope, ", ")))
			continue
		case !slices.Contains(declared[e.File], e.Test):
			breaks = append(breaks, fmt.Sprintf("%s does not declare a test %s", e.File, e.Test))
			continue
		case !slices.Contains(u.criteria, e.Criterion):
			breaks = append(breaks, fmt.Sprintf("%s is said to judge %q, which is not one of this unit's criteria (%s)", e.Test, e.Criterion, strings.Join(u.criteria, ", ")))
			continue
		case seen[key]:
			breaks = append(breaks, fmt.Sprintf("%s in %s is in the ledger twice; a test judges one criterion", e.Test, e.File))
			continue
		}
		seen[key], judged[e.Criterion] = true, true
		out = append(out, meta.TestRecord{Test: e.Test, File: e.File, Criterion: e.Criterion, Unit: u.id})
	}
	for _, f := range u.scope {
		for _, t := range declared[f] {
			if k := [2]string{f, t}; !seen[k] && !had[k] {
				breaks = append(breaks, fmt.Sprintf("%s in %s is not in the ledger: say which criterion it judges", t, f))
			}
		}
	}
	for _, c := range u.criteria {
		if !judged[c] {
			breaks = append(breaks, fmt.Sprintf("no test in the ledger judges %s", c))
		}
	}
	if len(entries) == 0 {
		breaks = append(breaks, "the ledger is empty")
	}
	return out, breaks
}

// byDeclaredName is a test as its file declares it, where the ledger names
// it qualified as its runner reports it — unittest's module.Class.test,
// pytest's file.py::Class::test — and its last part is one the file
// declares; the name as written otherwise.
func byDeclaredName(test string, declared []string) string {
	if slices.Contains(declared, test) {
		return test
	}
	last := test
	if i := strings.LastIndex(last, "::"); i >= 0 {
		last = last[i+2:]
	}
	if i := strings.LastIndex(last, "."); i >= 0 {
		last = last[i+1:]
	}
	if last != test && slices.Contains(declared, last) {
		return last
	}
	return test
}

// ledgerTests is the names of the tests in the ledger kept so far, of the
// units named, or of every unit where none are.
func (r *Run) ledgerTests(units ...string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var names []string
	for _, t := range r.ledger {
		if len(units) == 0 || slices.Contains(units, t.Unit) {
			names = append(names, t.Test)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// ledgerOf is the records of the ledger the unit named wrote.
func (r *Run) ledgerOf(unit string) []meta.TestRecord {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []meta.TestRecord
	for _, t := range r.ledger {
		if t.Unit == unit {
			out = append(out, t)
		}
	}
	return out
}

// ledgerOfAll is the whole ledger kept so far.
func (r *Run) ledgerOfAll() []meta.TestRecord {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.ledger)
}
