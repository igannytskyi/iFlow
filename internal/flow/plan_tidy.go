package flow

import (
	"fmt"
	"slices"
	"strings"

	"github.com/igannytskyi/iflow/internal/method/meta"
)

// tidy mends in a planner's draft what the method decides and no model
// need: where it is said, a criterion is served, a unit writes something,
// and a test file is one unit's. A model is sent back only for what only it
// can decide — what each unit does, and how. It returns what it mended, to
// be said; the draft is changed in place.
func (r *Run) tidy(p *planDraft) []string {
	var said []string
	byTests, all := r.byTests(), r.criterionIDs()
	isCode := func(t ticket) bool { return meta.UnitKind(t.Kind) == meta.CodeUnit }
	isTests := func(t ticket) bool { return meta.UnitKind(t.Kind) == meta.TestsUnit }
	lastCode := func() int {
		for i := len(p.Units) - 1; i >= 0; i-- {
			if isCode(p.Units[i]) {
				return i
			}
		}
		return -1
	}
	if lastCode() < 0 {
		return nil // no code to give anything to: the planner's to mend
	}
	// A unit that writes nothing does nothing: what it serves, the unit that
	// completes the change serves.
	for i := 0; i < len(p.Units); i++ {
		if t := p.Units[i]; len(t.Scope) == 0 && (isCode(t) || isTests(t)) {
			p.Units = slices.Delete(p.Units, i, i+1)
			i--
			if l := lastCode(); l >= 0 {
				p.Units[l].Criteria = union(p.Units[l].Criteria, t.Criteria)
			}
			said = append(said, fmt.Sprintf("%q writes nothing and is taken out; what it served, the last code unit serves", t.Title))
		}
	}
	// A test file is one tests unit's: those writing the same file are one.
	for i := 0; i < len(p.Units); i++ {
		if !isTests(p.Units[i]) {
			continue
		}
		for j := i + 1; j < len(p.Units); j++ {
			if !isTests(p.Units[j]) || !slices.ContainsFunc(p.Units[j].Scope, func(f string) bool { return slices.Contains(p.Units[i].Scope, f) }) {
				continue
			}
			a, b := &p.Units[i], p.Units[j]
			a.Scope, a.Criteria, a.Requirements = union(a.Scope, b.Scope), union(a.Criteria, b.Criteria), union(a.Requirements, b.Requirements)
			a.Tasks, a.Reads, a.Uses = append(a.Tasks, b.Tasks...), union(a.Reads, b.Reads), union(a.Uses, b.Uses)
			a.Constraints, a.EdgeCases, a.DoneWhen = union(a.Constraints, b.Constraints), union(a.EdgeCases, b.EdgeCases), union(a.DoneWhen, b.DoneWhen)
			a.Objective = strings.TrimSpace(a.Objective + " " + b.Objective)
			said = append(said, fmt.Sprintf("%q and %q write the same test file and are one tests unit", a.Title, b.Title))
			p.Units = slices.Delete(p.Units, j, j+1)
			j--
		}
	}
	// A tests unit judges only what the new tests judge.
	for i := range p.Units {
		t := &p.Units[i]
		if !isTests(*t) {
			continue
		}
		kept := slices.DeleteFunc(slices.Clone(t.Criteria), func(c string) bool { return !slices.Contains(byTests, c) })
		if len(kept) < len(t.Criteria) && len(kept) > 0 {
			said = append(said, fmt.Sprintf("%q named criteria the new tests do not judge; they are the code's", t.Title))
			t.Criteria = kept
		}
	}
	// Every criterion is made true by a code unit: one none serves, the
	// unit that completes the change serves.
	l := lastCode()
	for _, c := range all {
		if !slices.ContainsFunc(p.Units, func(t ticket) bool { return isCode(t) && slices.Contains(t.Criteria, c) }) {
			p.Units[l].Criteria = append(p.Units[l].Criteria, c)
			said = append(said, fmt.Sprintf("%s was served by no code unit; %q, which completes the change, serves it", c, p.Units[l].Title))
		}
	}
	return said
}

// union is a, with what of b it lacks, in order.
func union(a, b points) points {
	out := slices.Clone(a)
	for _, x := range b {
		if !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}
