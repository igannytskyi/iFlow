package meta

import (
	"fmt"
	"slices"
	"strings"
)

// ShortScope is how many files a change on the short route may touch at
// most.
const ShortScope = 3

// Short says whether the specification takes the short route.
func (s Specification) Short() bool { return s.Route == ShortRoute }

// longClasses are the classes of change the short route never carries:
// new behaviour bound by a contract (C3) and an effect only production
// shows (C4) are judged by tests written for them or a baseline, which
// the short route has none of (12-06: a C3 change to the deploy task, the
// CLI and the service's lifecycle took it, with no test). What preserves
// behaviour (C1), repairs a defect (C2) or a person judges (C5) it may.
var longClasses = []Class{"C3", "C4"}

// ShortBreaches is every way a specification on the short route is not a
// change the short route may carry: one of class C3 or C4, one that
// writes tests first, touches a whole folder or more than ShortScope
// files. Its criteria are decided by the person or by the tests already
// there, and one agent carries it whole. A specification on the full route
// breaks nothing here.
func ShortBreaches(s Specification) []string {
	if !s.Short() {
		return nil
	}
	var out []string
	if slices.Contains(longClasses, s.Class) {
		out = append(out, fmt.Sprintf("it is of class %s — new behaviour, judged by tests written for it — which the short route does not carry", s.Class))
	}
	if len(s.NewTests) > 0 {
		out = append(out, "it writes new tests ("+strings.Join(s.NewTests, ", ")+"), which only the full route writes, before the code")
	}
	for _, c := range s.Criteria {
		if c.New {
			out = append(out, c.ID+" is judged by new tests, which only the full route writes")
		}
	}
	if n := len(s.Scope.Included); n > ShortScope {
		out = append(out, fmt.Sprintf("it may touch %d files, and the short route %d at most", n, ShortScope))
	}
	for _, p := range s.Scope.Included {
		if strings.HasSuffix(p, "/") {
			out = append(out, "its scope holds the folder "+p+", and the short route names each file it touches")
		}
	}
	return out
}

// ShortPlanBreaches is every way the plan of a specification on the short
// route is not the one it takes: a single code unit, its scope the
// specification's, serving every criterion — derived from the
// specification, with nothing left to divide.
func ShortPlanBreaches(p Plan, s Specification) []string {
	if !s.Short() {
		return nil
	}
	if len(p.Units) != 1 {
		return []string{fmt.Sprintf("it has %d units, and a change on the short route one", len(p.Units))}
	}
	u := p.Units[0]
	var out []string
	if u.Kind != CodeUnit {
		out = append(out, fmt.Sprintf("%s is a %s unit, and the short route's one unit writes the code", u.ID, u.Kind))
	}
	if !sameSet(u.Scope, s.Scope.Included) {
		out = append(out, fmt.Sprintf("%s may touch %s, and not the specification's scope, %s", u.ID, strings.Join(u.Scope, ", "), strings.Join(s.Scope.Included, ", ")))
	}
	var all []string
	for _, c := range s.Criteria {
		all = append(all, c.ID)
	}
	if !sameSet(u.Criteria, all) {
		out = append(out, fmt.Sprintf("%s serves %s, and not every criterion, %s", u.ID, strings.Join(u.Criteria, ", "), strings.Join(all, ", ")))
	}
	return out
}

func sameSet(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(slices.Compact(a), slices.Compact(b))
}
