package meta

import (
	"strings"
	"testing"
)

// New behaviour (C3) and an effect only production shows (C4) never take
// the short route; what preserves behaviour, repairs a defect or a person
// judges may.
func TestTheShortRouteCarriesNoNewBehaviour(t *testing.T) {
	for class, refused := range map[Class]bool{"C1P": false, "C1T": false, "C2": false, "C3": true, "C4": true, "C5": false} {
		s := Specification{Route: ShortRoute, Class: class, Scope: Scope{Included: []string{"a.go"}}}
		said := strings.Join(ShortBreaches(s), "; ")
		if got := strings.Contains(said, "class "+string(class)); got != refused {
			t.Errorf("%s: refused %v (%s)", class, got, said)
		}
	}
}
