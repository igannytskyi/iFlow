package rex

import (
	"strings"
	"testing"

	"github.com/igannytskyi/iflow/internal/service"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// A run's path shows each area by how it stands, the area at work with
// its last steps and a step gone wrong in red, and the question it asks.
func TestARunsPathShowsEachAreaAsItStands(t *testing.T) {
	t.Parallel()
	st := service.State{RunDelta: protocol.RunDelta{Statement: "shout the greeting", Question: "Accept the plan?",
		Steps: []protocol.Step{{Area: 1, Text: "the intent is clear"}, {Area: 2, Text: "planning"}, {Area: 2, Text: "a unit is too big", Bad: true}}}}
	st.Areas[1], st.Areas[2] = protocol.Done, protocol.Waiting
	got := livePhases(st)
	for _, want := range []string{"shout the greeting", paint(green, "✓") + " 1 intent", paint(magenta, "?") + " 2 " + paint(bold, "plan"),
		paint(dim, "    the intent is clear"), paint(red, "  ! a unit is too big"), "waits for you", "Accept the plan?", paint(dim, "·") + " 6 landing"} {
		if !strings.Contains(got, want) {
			t.Errorf("the path does not show %q:\n%s", want, got)
		}
	}
}

// A stopped change's path shows how far it came, where it stopped, the
// last of its record in each area, and why it stopped.
func TestAStoppedChangesPathShowsWhyItStopped(t *testing.T) {
	t.Parallel()
	got := stillPhases(protocol.ChangeDoc{
		Change: protocol.Change{Name: "shout", State: protocol.Stopped, Reached: 5, Stopped: 5},
		Record: []protocol.Crossing{
			{Stage: "execution", Object: "CA-001-01", Note: "written"},
			{Stage: "assurance", Object: "VE-001-01", Note: "failed"},
			{Stage: "stopped", Object: "INT-001", Note: "the tests do not judge CR-001-01"},
		},
	})
	for _, want := range []string{paint(green, "✓") + " 4 execution", paint(red, "✗") + " 5 assurance", "CA-001-01 written", "VE-001-01 failed", "why it stopped", "the tests do not judge CR-001-01", "/fix"} {
		if !strings.Contains(got, want) {
			t.Errorf("the path does not show %q:\n%s", want, got)
		}
	}
}
