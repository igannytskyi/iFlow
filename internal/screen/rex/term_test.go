package rex

import (
	"slices"
	"testing"
)

// The mouse's presses are read as the rows pressed on, its wheel as rows
// to move, a report cut off is kept for the rest, what else is typed is
// passed over, and Ctrl-C ends the pane.
func TestTheMouseIsReadAsRowsPressedAndTurned(t *testing.T) {
	t.Parallel()
	got, rest, quit := clicks([]byte("x\x1b[<0;5;3M\x1b[<0;5;3m\x1b[<65;1;1M\x1b[A\x1b[<64;1;1M\x1b[<0;2"))
	if want := []click{{row: 2}, {row: -1, wheel: wheelRows}, {row: -1, wheel: -wheelRows}}; !slices.Equal(got, want) || quit {
		t.Errorf("read %v (quit %v), not %v", got, quit, want)
	}
	if string(rest) != "\x1b[<0;2" {
		t.Errorf("kept %q", rest)
	}
	if _, _, quit := clicks([]byte("\x03")); !quit {
		t.Error("Ctrl-C does not end the pane")
	}
}
