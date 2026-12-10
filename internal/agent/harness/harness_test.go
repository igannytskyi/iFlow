package harness

import "testing"

// An agent's step reads as one line for a person following it; what it
// cost says nothing to them.
func TestAnAgentsStepReadsAsALine(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		e    Event
		want string
	}{
		{Event{Kind: Called, Tool: "write_file", Detail: "greet.go"}, "› write_file greet.go"},
		{Event{Kind: Said, Detail: "done"}, "done"},
		{Event{Kind: Got, Detail: "ok"}, "  ← ok"},
		{Event{Kind: Spent}, ""},
	} {
		if got := c.e.Line(); got != c.want {
			t.Errorf("%+v reads %q, not %q", c.e, got, c.want)
		}
	}
}
