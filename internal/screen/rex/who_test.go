package rex

import (
	"testing"
)

// A who's console is read in colour: its commands, the tests passing and
// failing, what its agent does.
func TestAWhosConsoleIsReadInColour(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]string{
		"$ go test ./...":         paint(bold+cyan, "$ go test ./..."),
		"ok  	example/greet	0.2s": paint(green, "ok  	example/greet	0.2s"),
		"--- FAIL: TestShout":     paint(red, "--- FAIL: TestShout"),
		"› write_file greet.go":   paint(yellow, "› write_file greet.go"),
		"— failed in 2s":          paint(red+bold, "— failed in 2s"),
	} {
		if got := coloured(line); got != want {
			t.Errorf("%q reads %q, not %q", line, got, want)
		}
	}
}
