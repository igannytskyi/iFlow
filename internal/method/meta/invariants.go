package meta

import (
	"fmt"
	"slices"
	"strings"
)

// Breach is one invariant a plan breaks: which, of which unit, and why.
type Breach struct {
	Invariant string // P1 … P12, as docs/method/execution.md numbers them
	Unit      string // the unit's id, or empty for the plan as a whole
	Why       string
}

func (b Breach) String() string {
	if b.Unit == "" {
		return b.Invariant + ": " + b.Why
	}
	return b.Invariant + ": " + b.Unit + " " + b.Why
}

// PlanBreaches is every invariant the plan p breaks that it and its
// specification s decide alone: what each unit may write and which criteria
// it serves. What only the estate can decide — whether a file it reads is
// there (P11), how much a unit weighs (P13) — is held at planning, against
// the estate as it stood then.
//
// Every unit writes the tests that judge what it serves and the code that
// passes them; units run in the plan's order where they share files.
func PlanBreaches(p Plan, s Specification) []Breach {
	var out []Breach
	add := func(inv, unit, format string, args ...any) {
		out = append(out, Breach{inv, unit, fmt.Sprintf(format, args...)})
	}
	all := map[string]bool{}
	for _, c := range s.Criteria {
		all[c.ID] = true
	}
	// P1: a plan has a unit.
	if len(p.Units) == 0 {
		add("P1", "", "has no unit")
	}
	// The new tests are any unit's to write, even where the scope excludes
	// them from code.
	allowed := append(slices.Clone(s.Scope.Included), s.NewTests...)
	excluded := slices.DeleteFunc(slices.Clone(s.Scope.Excluded), func(f string) bool { return slices.Contains(s.NewTests, f) })
	for _, u := range p.Units {
		// P2: every unit names a scope and what it is to do.
		if len(u.Scope) == 0 {
			add("P2", u.ID, "has no scope: a unit writes files")
		}
		if u.Brief == "" {
			add("P2", u.ID, "has no brief: what its agent is to do")
		}
		// P3: a unit writes only what the specification lets the change
		// write. A folder it names ("internal/ui/") holds every file under
		// it; what it excludes, no unit writes.
		for _, f := range u.Scope {
			if !Covers(allowed, f) || slices.Contains(excluded, f) {
				add("P3", u.ID, "would write %s, which the specification does not let the change write", f)
			}
		}
		// P5: every unit serves a criterion of the specification.
		if len(u.Criteria) == 0 {
			add("P5", u.ID, "serves no criterion")
		}
		for _, c := range u.Criteria {
			if !all[c] {
				add("P5", u.ID, "names %s, which is not a criterion of the specification", c)
			}
		}
		// P12: no unit writes what judges the change but the new tests.
		for _, f := range u.Scope {
			if slices.Contains(s.NewTests, f) {
				continue
			}
			if slices.ContainsFunc(s.Arbiters, func(a Arbiter) bool { return a.Path == f }) || slices.Contains(s.SuiteTests, f) {
				add("P12", u.ID, "would write %s, which judges the change", f)
			}
		}
	}
	// P4: every new test file is written by exactly one unit, whole.
	for _, t := range s.NewTests {
		n := 0
		for _, u := range p.Units {
			if slices.Contains(u.Scope, t) {
				n++
			}
		}
		if n != 1 {
			add("P4", "", "%s is written by %d units; by exactly one", t, n)
		}
	}
	// P5: every criterion is made true by a unit.
	for _, c := range s.Criteria {
		if !slices.ContainsFunc(p.Units, func(u WorkUnit) bool { return slices.Contains(u.Criteria, c.ID) }) {
			add("P5", "", "no unit serves %s", c.ID)
		}
	}
	return out
}

// Covers says whether a scope holds the file f: named in it, or under a
// folder it names with a trailing slash.
func Covers(scope []string, f string) bool {
	return slices.ContainsFunc(scope, func(s string) bool {
		return s == f || strings.HasSuffix(s, "/") && strings.HasPrefix(f, s)
	})
}
