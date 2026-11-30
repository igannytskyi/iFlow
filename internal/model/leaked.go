package model

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// Some servers fail to read a model's own tool-call format and hand it back
// as the answer's text. DeepSeek's reads
//
//	<｜DSML｜ calls>
//	<｜DSML｜ invoke name="read_file">
//	<｜DSML｜ parameter name="path" string="true">internal/meta/meta.go</｜DSML｜ parameter>
//	<｜DSML｜ parameter name="from" string="false">400</｜DSML｜ parameter>
//	</｜DSML｜ invoke>
//	</｜DSML｜ calls>
//
// where string="false" marks a value written as JSON. Such a turn is a call
// of tools, not words for the person, and is read as one.

// leakMark opens every tag of the leaked format.
const leakMark = "<｜DSML｜"

var (
	leakedInvoke = regexp.MustCompile(`(?s)<｜DSML｜\s*invoke\s+name="([^"]+)"\s*>(.*?)</｜DSML｜\s*invoke\s*>`)
	leakedParam  = regexp.MustCompile(`(?s)<｜DSML｜\s*parameter\s+name="([^"]+)"(?:\s+string="(true|false)")?\s*>(.*?)</｜DSML｜\s*parameter\s*>`)
)

// leakedCalls reads the tool calls written into text in the leaked format:
// the calls, and the words before them. ok is false when text holds none.
func leakedCalls(text string) (calls []ToolCall, words string, ok bool) {
	at := strings.Index(text, leakMark)
	if at < 0 {
		return nil, text, false
	}
	for i, inv := range leakedInvoke.FindAllStringSubmatch(text[at:], -1) {
		args := map[string]any{}
		for _, p := range leakedParam.FindAllStringSubmatch(inv[2], -1) {
			var v any = p[3]
			if p[2] == "false" {
				var j any
				if json.Unmarshal([]byte(strings.TrimSpace(p[3])), &j) == nil {
					v = j
				}
			}
			args[p[1]] = v
		}
		b, err := json.Marshal(args)
		if err != nil {
			return nil, text, false
		}
		c := ToolCall{ID: fmt.Sprintf("leaked-%d", i), Type: "function"}
		c.Function.Name, c.Function.Arguments = inv[1], string(b)
		calls = append(calls, c)
	}
	if len(calls) == 0 {
		return nil, text, false
	}
	return calls, strings.TrimSpace(text[:at]), true
}

// readLeaked makes a turn whose tool calls came back as text the call of
// tools it is.
func readLeaked(m Message) Message {
	if len(m.ToolCalls) > 0 {
		return m
	}
	if calls, words, ok := leakedCalls(m.Content); ok {
		m.ToolCalls, m.Content = calls, words
	}
	return m
}

// heldBack is how much of text may be shown to the person while it is
// written: all of it, short of the leaked format and of a tail that may yet
// turn out to open it.
func heldBack(text string) int {
	if at := strings.Index(text, leakMark); at >= 0 {
		return at
	}
	for n := min(len(leakMark)-1, len(text)); n > 0; n-- {
		if strings.HasPrefix(leakMark, text[len(text)-n:]) {
			return len(text) - n
		}
	}
	return len(text)
}
