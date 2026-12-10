package rex

import (
	"encoding/base64"
	"testing"
)

// How a task stands is said as the protocol asks: one line, base64, and
// nothing a terminal would read as the sequence's end.
func TestHowATaskStandsIsSaidAsTheProtocolAsks(t *testing.T) {
	t.Parallel()
	seq := programStatus(standingAs{"blocked", "question", "Accept\nthe \x1b\\specification?", 0})
	want := "\x1b]7501;state=blocked:kind=question:app=iflow:progress=0:msg=" + base64.StdEncoding.EncodeToString([]byte("Accept the \\specification?")) + "\x1b\\"
	if seq != want {
		t.Errorf("said %q, not %q", seq, want)
	}
}
