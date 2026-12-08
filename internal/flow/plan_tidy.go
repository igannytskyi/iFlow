package flow

import (
	"fmt"
	"slices"
)

// tidy mends in a planner's draft what the method decides and no model
// need: a unit writes something, and every criterion is served. A model is
// sent back only for what only it can decide — what each unit does, and
// how. It returns what it mended, to be said; the draft is changed in place.
func (r *Run) tidy(p *planDraft) []string {
	var said []string
	// A unit that writes nothing does nothing: what it serves, the unit that
	// completes the change serves.
	for i := 0; i < len(p.Units) && len(p.Units) > 1; i++ {
		if t := p.Units[i]; len(t.Scope) == 0 {
			p.Units = slices.Delete(p.Units, i, i+1)
			i--
			last := &p.Units[len(p.Units)-1]
			last.Criteria = union(last.Criteria, t.Criteria)
			said = append(said, fmt.Sprintf("%q writes nothing and is taken out; what it served, the last unit serves", t.Title))
		}
	}
	if len(p.Units) == 0 {
		return said
	}
	// Every criterion is made true by a unit: one none serves, the unit
	// that completes the change serves.
	last := &p.Units[len(p.Units)-1]
	for _, c := range r.criterionIDs() {
		if !slices.ContainsFunc(p.Units, func(t ticket) bool { return slices.Contains(t.Criteria, c) }) {
			last.Criteria = append(last.Criteria, c)
			said = append(said, fmt.Sprintf("%s was served by no unit; %q, which completes the change, serves it", c, last.Title))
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
