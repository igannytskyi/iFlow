package rex

import (
	"encoding/json"
	"strings"
)

// event is a line of a test runner that writes its events as JSON, as Go's
// test2json does: what happened, and what the test said.
type event struct {
	Action string `json:"Action"`
	Output string `json:"Output"`
}

// said is what a console line says as a person reads it: a runner's JSON
// event read as the line its test said — kept is false for an event that
// says nothing — and any other line as it is.
func said(line string) (text string, kept bool) {
	if !strings.HasPrefix(line, "{") {
		return line, true
	}
	var e event
	if json.Unmarshal([]byte(line), &e) != nil || e.Action == "" {
		return line, true
	}
	if e.Action != "output" && e.Action != "build-output" {
		return "", false
	}
	out := strings.TrimRight(e.Output, "\n")
	return out, out != ""
}
