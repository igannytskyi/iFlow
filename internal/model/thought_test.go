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
// once, thinking little; what both cost is counted.
func TestAnAnswerThoughtToItsEndIsAskedAgainThinkingLittle(t *testing.T) {
	var efforts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Reasoning struct {
				Effort string `json:"effort"`
			} `json:"reasoning"`
		}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &req)
		efforts = append(efforts, req.Reasoning.Effort)
		if req.Reasoning.Effort == "low" {
			io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"the answer"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5,"cost":0.001}}`)
			return
		}
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":""},"finish_reason":"length"}],"usage":{"prompt_tokens":10,"completion_tokens":32000,"cost":0.02}}`)
	}))
	defer srv.Close()
	o := OpenAI{BaseURL: srv.URL + "/openrouter.ai/v1", Key: "k", Model: "m", Effort: "medium"}
	got, u, err := o.Ask(context.Background(), "s", "q")
	if err != nil || got != "the answer" {
		t.Fatalf("%q %v", got, err)
	}
	if len(efforts) != 2 || efforts[0] != "medium" || efforts[1] != "low" {
		t.Errorf("asked with efforts %v", efforts)
	}
	if u.Output != 32005 || u.CostUSD < 0.0209 {
		t.Errorf("both turns were not counted: %+v", u)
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
