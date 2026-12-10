package rex

import (
	"encoding/base64"
	"testing"

	"github.com/igannytskyi/iflow/internal/service"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// How a task stands is said as the protocol asks: one line, base64, the
// share of its areas done while it is at work, and nothing a terminal
// would read as the sequence's end.
func TestHowATaskStandsIsSaidAsTheProtocolAsks(t *testing.T) {
	t.Parallel()
	working := service.State{RunDelta: protocol.RunDelta{Steps: []protocol.Step{{Text: "asking the author"}}}}
	working.Areas[1], working.Areas[2], working.Areas[3] = protocol.Done, protocol.Done, protocol.Done
	if got := standing(protocol.Change{}, working, true); got != (standingAs{"working", "", "asking the author", 50}) {
		t.Errorf("a run at work stands as %+v", got)
	}
	failed := service.State{RunDelta: protocol.RunDelta{Finished: true, Outcome: protocol.EndFailed, Error: "it broke"}}
	if got := standing(protocol.Change{}, failed, true); got.state != "error" || got.msg != "it broke" {
		t.Errorf("a failed run stands as %+v", got)
	}
	if got := standing(protocol.Change{State: protocol.Stopped}, service.State{}, false); got.state != "idle" {
		t.Errorf("a stopped change stands as %+v", got)
	}
	seq := programStatus(standingAs{"blocked", "question", "Accept\nthe \x1b\\specification?", 0})
	want := "\x1b]7501;state=blocked:kind=question:app=iflow:progress=0:msg=" + base64.StdEncoding.EncodeToString([]byte("Accept the \\specification?")) + "\x1b\\"
	if seq != want {
		t.Errorf("said %q, not %q", seq, want)
	}
}
