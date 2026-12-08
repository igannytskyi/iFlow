package flow

import (
	"testing"
)

// A partial mend is asked only of a model whose answer may leave keys out:
// one held to a strict schema writes every key, and the keys it leaves
// would come back emptied.
func TestAPartialMendIsAskedOnlyWhereKeysMayBeLeftOut(t *testing.T) {
	t.Parallel()
	if !freeForm(stubModel{}) {
		t.Error("a model asked with no schema is not free to leave keys out")
	}
	if freeForm(shapedStub{}) {
		t.Error("a model held to a schema is asked to leave keys out")
	}
}
