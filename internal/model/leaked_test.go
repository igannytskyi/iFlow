package model

import (
	"encoding/json"
	"testing"
)

// What DeepSeek's server handed back through OpenRouter as an answer's text.
const leakedSample = "Let me look.\n<｜DSML｜ calls>\n<｜DSML｜ invoke name=\"read_file\">\n<｜DSML｜ parameter name=\"path\" string=\"true\">internal/meta/meta.go</｜DSML｜ parameter>\n<｜DSML｜ parameter name=\"from\" string=\"false\">400</｜DSML｜ parameter>\n</｜DSML｜ invoke>\n<｜DSML｜ invoke name=\"search\">\n<｜DSML｜ parameter name=\"pattern\" string=\"true\">Relies|relies_on</｜DSML｜ parameter>\n</｜DSML｜ invoke>\n</｜DSML｜ calls>"

func TestToolCallsWrittenAsTextAreReadAsCalls(t *testing.T) {
	m := readLeaked(Message{Role: "assistant", Content: leakedSample})
	if m.Content != "Let me look." {
		t.Fatalf("words = %q", m.Content)
	}
	if len(m.ToolCalls) != 2 || m.ToolCalls[0].Function.Name != "read_file" || m.ToolCalls[1].Function.Name != "search" {
		t.Fatalf("calls = %+v", m.ToolCalls)
	}
	var args map[string]any
	if err := json.Unmarshal([]byte(m.ToolCalls[0].Function.Arguments), &args); err != nil {
		t.Fatal(err)
	}
	if args["path"] != "internal/meta/meta.go" || args["from"] != float64(400) {
		t.Fatalf("arguments = %v", args)
	}
	if m.ToolCalls[0].ID == m.ToolCalls[1].ID {
		t.Fatal("two calls share an id")
	}
}

func TestPlainWordsAreLeftAlone(t *testing.T) {
	m := readLeaked(Message{Content: "a < b, and that is all"})
	if len(m.ToolCalls) != 0 || m.Content != "a < b, and that is all" {
		t.Fatalf("%+v", m)
	}
}

func TestTheLeakedFormatIsNeverShownWhileWritten(t *testing.T) {
	for text, want := range map[string]int{
		"hello":               5,
		"hello <":             6,
		"hello <｜DS":          6,
		"hello <｜DSML｜ calls": 6,
		"a < b":               5,
	} {
		if got := heldBack(text); got != want {
			t.Errorf("heldBack(%q) = %d, want %d", text, got, want)
		}
	}
}
