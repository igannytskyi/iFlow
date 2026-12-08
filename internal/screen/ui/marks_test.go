package ui

import (
	"slices"
	"testing"

	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// The graph names each agent at work by its unit and what it did last; an
// agent that ended is not at work, and what it was answered or what it has
// spent is not what it did.
func TestTheGraphNamesTheAgentsAtWork(t *testing.T) {
	got := atWork(map[string][]protocol.Event{
		"WU-001-02": {{Kind: protocol.KindCalled, Tool: "read_file", Detail: "greet.go"}, {Kind: protocol.KindGot, Detail: "package greet\n…"}, {Kind: protocol.KindSpent}},
		"WU-001-01": {{Kind: protocol.KindCalled, Tool: "write_file", Detail: "a.go"}, {Kind: protocol.KindEnded}},
		"WU-001-03": {{Kind: protocol.KindSaid, Detail: "the tests\n  build"}},
	})
	want := []string{"WU-001-02 · read_file greet.go", "WU-001-03 · said the tests build"}
	if !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}
