package rex

import "testing"

// A runner's JSON event is read as the line its test said, an event that
// says nothing is not read, and any other line is read as it is.
func TestARunnersJSONIsReadAsWhatItsTestSaid(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]struct {
		text string
		kept bool
	}{
		`{"Action":"output","Test":"TestShout","Output":"--- PASS: TestShout (0.00s)\n"}`: {"--- PASS: TestShout (0.00s)", true},
		`{"Action":"build-output","Output":"greet.go:3: undefined: shout\n"}`:             {"greet.go:3: undefined: shout", true},
		`{"Action":"pass","Test":"TestShout"}`:                                            {"", false},
		`{"not":"an event"}`:                                                              {`{"not":"an event"}`, true},
		"ok  	example/greet	0.2s":                                                         {"ok  	example/greet	0.2s", true},
	} {
		if text, kept := said(line); text != want.text || kept != want.kept {
			t.Errorf("%q is read as %q, %v", line, text, kept)
		}
	}
}
