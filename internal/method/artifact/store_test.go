package artifact

import (
	"testing"

	"github.com/igannytskyi/iflow/internal/method/meta"
)

// A record is parted at the last writing of its specification: a sending
// back is of the version before it, not a writing; one never written is
// all since.
func TestARecordIsPartedWhereItsSpecificationWasLastWritten(t *testing.T) {
	t.Parallel()
	record := []meta.Crossing{
		{Stage: "intent", Note: "x"},
		{Stage: "specification", Note: SpecWrittenAs + "C2; 3 criteria"},
		{Stage: "specification", Note: "sent back by a person: reword the last"},
		{Stage: "specification", Note: SpecWrittenAgain},
		{Stage: "review", Note: "reviewed"},
	}
	if before, since := SinceWritten(record); len(before) != 3 || len(since) != 2 {
		t.Errorf("parted %d and %d", len(before), len(since))
	}
	if before, since := SinceWritten(record[:3]); len(before) != 1 || len(since) != 2 {
		t.Errorf("sent back and not yet written again, parted %d and %d", len(before), len(since))
	}
	if before, since := SinceWritten(record[:1]); before != nil || len(since) != 1 {
		t.Errorf("never written, parted %d and %d", len(before), len(since))
	}
}
