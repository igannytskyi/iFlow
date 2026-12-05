package service

import (
	"testing"

	"github.com/igannytskyi/iflow/internal/agent/harness"
	"github.com/igannytskyi/iflow/internal/agent/llm"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// What an agent did reaches a screen as the protocol names it: every kind
// the harness has is one the protocol has, and what its turn cost goes with
// it.
func TestAnAgentsEventIsToldInTheProtocolsTerms(t *testing.T) {
	t.Parallel()
	for h, want := range map[harness.Kind]protocol.EventKind{
		harness.Said: protocol.KindSaid, harness.Called: protocol.KindCalled, harness.Got: protocol.KindGot,
		harness.Refused: protocol.KindRefused, harness.Spent: protocol.KindSpent, harness.Ended: protocol.KindEnded,
	} {
		if got := eventOf(harness.Event{Kind: h}).Kind; got != want {
			t.Errorf("eventOf(%q).Kind = %q, want %q", h, got, want)
		}
	}
	turn := llm.Usage{Model: "m", Input: 3, CacheRead: 5, CacheWrite: 7, Output: 11, CostUSD: 0.5}
	if got, want := eventOf(harness.Event{Kind: harness.Called, Usage: turn}).Usage, (protocol.Usage{Model: "m", Input: 3, CacheRead: 5, CacheWrite: 7, Output: 11, CostUSD: 0.5}); got != want {
		t.Errorf("eventOf(…).Usage = %+v, want %+v", got, want)
	}
}
