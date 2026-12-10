package rex

import (
	"testing"
	"time"
)

// A who's console is read in colour — its commands, the tests passing and
// failing, how each command ended — and tells how the who stands.
func TestAWhosConsoleIsReadInColourAndTellsHowItStands(t *testing.T) {
	t.Parallel()
	r := &reading{}
	for line, want := range map[string]string{
		"$ go test ./...":         paint(bold+cyan, "$ go test ./..."),
		"ok  	example/greet	0.2s": paint(green, "ok  	example/greet	0.2s"),
		"--- FAIL: TestShout":     paint(red, "--- FAIL: TestShout"),
		"› write_file greet.go":   paint(yellow, "› write_file greet.go"),
	} {
		if got := r.line(line); got != want {
			t.Errorf("%q reads %q, not %q", line, got, want)
		}
	}
	r = &reading{}
	r.line("$ go test ./...")
	if s := r.standing(true, 0); s.state != "working" || s.msg != "go test ./..." {
		t.Errorf("a who running a command stands %+v", s)
	}
	r.line("— failed in 2s")
	if s := r.standing(true, time.Hour); s.state != "idle" {
		t.Errorf("a who quiet while its task is carried stands %+v", s)
	}
	if s := r.standing(false, 0); s.state != "error" || s.msg != "failed: go test ./..." {
		t.Errorf("a who whose last command failed stands %+v", s)
	}
	r.line("$ go vet ./...")
	r.line("— passed in 1s")
	if s := r.standing(false, 0); s.state != "done" {
		t.Errorf("a who whose last command passed stands %+v", s)
	}
}
