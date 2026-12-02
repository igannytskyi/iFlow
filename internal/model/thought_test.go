package model

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A turn that thought until its length and said nothing is asked again,
// once, not thinking — at low too, which a model may take as it takes its
// default; what both cost is counted.
func TestAnAnswerThoughtToItsEndIsAskedAgainNotThinking(t *testing.T) {
	for _, effort := range []string{"medium", "low", ""} {
		var asked []string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var req struct {
				Reasoning *struct {
					Effort  string `json:"effort"`
					Enabled *bool  `json:"enabled"`
				} `json:"reasoning"`
			}
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &req)
			switch {
			case req.Reasoning == nil:
				asked = append(asked, "")
			case req.Reasoning.Enabled != nil && !*req.Reasoning.Enabled:
				asked = append(asked, "off")
				io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"the answer"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5,"cost":0.001}}`)
				return
			default:
				asked = append(asked, req.Reasoning.Effort)
			}
			io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":""},"finish_reason":"length"}],"usage":{"prompt_tokens":10,"completion_tokens":32000,"cost":0.02}}`)
		}))
		o := OpenAI{BaseURL: srv.URL + "/openrouter.ai/v1", Key: "k", Model: "m", Effort: effort}
		got, u, err := o.Ask(context.Background(), "s", "q")
		srv.Close()
		if err != nil || got != "the answer" {
			t.Fatalf("at %q: %q %v", effort, got, err)
		}
		if len(asked) != 2 || asked[0] != effort || asked[1] != "off" {
			t.Errorf("at %q: asked %v", effort, asked)
		}
		if u.Output != 32005 || u.CostUSD < 0.0209 {
			t.Errorf("at %q: both turns were not counted: %+v", effort, u)
		}
	}
}

// A turn cut at its length that said something is the answer as it is.
func TestAnAnswerCutAfterItBeganIsNotAskedAgain(t *testing.T) {
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"half an ans"},"finish_reason":"length"}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`)
	}))
	defer srv.Close()
	o := OpenAI{BaseURL: srv.URL + "/openrouter.ai/v1", Key: "k", Model: "m", Effort: "medium"}
	if got, _, _ := o.Ask(context.Background(), "s", "q"); got != "half an ans" || n != 1 {
		t.Errorf("got %q after %d asks", got, n)
	}
}
