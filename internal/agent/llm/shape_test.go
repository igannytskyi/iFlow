package llm

import (
	"strings"
	"testing"
)

// Where an answer does not read, the model is told where and what: the
// key and the item, what it holds and what is asked — not the decoder's
// words for its own types.
func TestWhereAnAnswerDoesNotReadIsSaid(t *testing.T) {
	type doc struct {
		Requirements []string `json:"requirements"`
	}
	type draft struct {
		Later    []string `json:"later"`
		Document doc      `json:"document"`
		Ready    bool     `json:"ready"`
	}
	for answer, want := range map[string]string{
		`{"later": [{"id": "L1", "text": "x"}]}`:                `at "later", item 1 it holds an object where a string is asked`,
		`{"document": {"requirements": ["a", {"id": "FR-1"}]}}`: `at "document", "requirements", item 2 it holds an object where a string is asked`,
		`{"ready": "yes"}`:       `at "ready" it holds a string where true or false is asked`,
		`{"later": ["a"], "": }`: `it is not well-formed JSON`,
	} {
		var d draft
		err := JSON(answer, &d)
		if got := Unreadable(err, "draft"); !strings.Contains(got, want) {
			t.Errorf("%s: %q, want %q", answer, got, want)
		}
	}
}

// An answer that is JSON throughout is read whole, whatever its text
// quotes: a Markdown block inside one of its strings is not a fence around
// it. One wrapped in prose and a fence is still found inside the fence.
func TestAMarkdownBlockInsideTheJSONIsItsText(t *testing.T) {
	var v struct {
		Brief string `json:"brief"`
		N     int    `json:"n"`
	}
	inside := "{\"brief\": \"keep the ```bash\\n{ mise run test; }\\n``` block\", \"n\": 1}"
	if err := JSON(inside, &v); err != nil || v.N != 1 || !strings.Contains(v.Brief, "mise run test") {
		t.Errorf("read as %+v, %v", v, err)
	}
	v.N = 0
	if err := JSON("Here it is [as asked]:\n```json\n{\"n\": 2}\n```\nDone.", &v); err != nil || v.N != 2 {
		t.Errorf("a fenced answer read as %+v, %v", v, err)
	}
}
