package meta

import (
	"slices"
	"strings"
	"testing"
)

// goodPlan is a plan that holds to every invariant: two units, each writing
// its tests and its code, against a specification of two criteria.
func goodPlan() (Plan, Specification) {
	s := Specification{
		Criteria: []Criterion{{ID: "CR-1", New: true}, {ID: "CR-2"}},
		Scope:    Scope{Included: []string{"shout.go", "loud.go"}},
		NewTests: []string{"shout_test.go"}, SuiteTests: []string{"greet_test.go"},
		Arbiters: []Arbiter{{Path: "shout_test.go"}, {Path: "greet_test.go"}, {Path: "test.sh"}},
	}
	p := Plan{Units: []WorkUnit{
		{ID: "WU-1", Scope: []string{"shout.go", "shout_test.go"}, Criteria: []string{"CR-1"}, Brief: "shout"},
		{ID: "WU-2", Scope: []string{"loud.go"}, Criteria: []string{"CR-1", "CR-2"}, Brief: "loud"},
	}}
	return p, s
}

func TestAPlanThatHoldsBreaksNothing(t *testing.T) {
	p, s := goodPlan()
	if b := PlanBreaches(p, s); len(b) > 0 {
		t.Errorf("a plan that holds breaks %v", b)
	}
}

// Each invariant, broken alone, is named by its number.
func TestEachInvariantIsNamedWhenBroken(t *testing.T) {
	for _, tc := range []struct {
		want   string
		break_ func(p *Plan, s *Specification)
	}{
		{"P1", func(p *Plan, _ *Specification) { p.Units = nil }},
		{"P2", func(p *Plan, _ *Specification) { p.Units[1].Brief = "" }},
		{"P3", func(p *Plan, _ *Specification) { p.Units[1].Scope = append(p.Units[1].Scope, "main.go") }},
		{"P4", func(p *Plan, _ *Specification) { p.Units[0].Scope = []string{"shout.go"} }},
		{"P5", func(p *Plan, _ *Specification) { p.Units[1].Criteria = []string{"CR-1"} }},
		{"P12", func(p *Plan, s *Specification) {
			s.Scope.Included = append(s.Scope.Included, "test.sh")
			p.Units[1].Scope = append(p.Units[1].Scope, "test.sh")
		}},
	} {
		t.Run(tc.want, func(t *testing.T) {
			p, s := goodPlan()
			tc.break_(&p, &s)
			got := PlanBreaches(p, s)
			if !slices.ContainsFunc(got, func(b Breach) bool { return b.Invariant == tc.want }) {
				t.Errorf("breaking %s alone was not named: %v", tc.want, got)
			}
			for _, b := range got {
				if !strings.HasPrefix(b.String(), b.Invariant+": ") {
					t.Errorf("a breach does not begin with its invariant: %s", b)
				}
			}
		})
	}
}

// A folder the specification's scope names holds every file under it, for
// a unit to write (the live feed run of 11-29: "internal/ui/" was the
// scope, and feed.go under it was refused); what it excludes, or a file
// outside it, stays refused.
func TestAFolderInTheScopeHoldsItsFiles(t *testing.T) {
	p, s := goodPlan()
	s.Scope.Included = []string{"internal/ui/"}
	s.Scope.Excluded = []string{"internal/ui/feed_test.go"}
	for i := range p.Units {
		for j, f := range p.Units[i].Scope {
			p.Units[i].Scope[j] = "internal/ui/" + f
		}
	}
	s.NewTests = []string{"internal/ui/shout_test.go"}
	breaksP3 := func() bool {
		return slices.ContainsFunc(PlanBreaches(p, s), func(b Breach) bool { return b.Invariant == "P3" })
	}
	if breaksP3() {
		t.Errorf("files under a folder of the scope were refused: %v", PlanBreaches(p, s))
	}
	p.Units[1].Scope = append(p.Units[1].Scope, "internal/ui/feed_test.go")
	if !breaksP3() {
		t.Error("a file the scope excludes was let written")
	}
	p.Units[1].Scope = []string{"internal/uix/shout.go"}
	if !breaksP3() {
		t.Error("a file beside the folder, not under it, was let written")
	}
}
