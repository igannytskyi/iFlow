package llm

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A model OpenRouter serves is ready where its key is taken and credit is
// left; refused or spent, it says so; any other server is not asked.
func TestAModelSaysWhetherItCanBePaid(t *testing.T) {
	for _, c := range []struct {
		status       int
		total, usage float64
		want         string
	}{
		{http.StatusOK, 10, 4, ""},
		{http.StatusOK, 10, 10, "no credit left"},
		{http.StatusUnauthorized, 0, 0, "refuses its key"},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/credits" || r.Header.Get("Authorization") != "Bearer k" {
				http.NotFound(w, r)
				return
			}
			w.WriteHeader(c.status)
			fmt.Fprintf(w, `{"data":{"total_credits":%g,"total_usage":%g}}`, c.total, c.usage)
		}))
		err := OpenAI{BaseURL: srv.URL, Key: "k", Model: "m", Provider: "openrouter"}.Ready(context.Background())
		srv.Close()
		if (c.want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%d, %g of %g: %v, want %q", c.status, c.usage, c.total, err, c.want)
		}
	}
	if err := (OpenAI{Provider: "openrouter", Model: "m"}).Ready(context.Background()); err == nil {
		t.Error("a model with no key was ready")
	}
	if err := (OpenAI{Provider: "ollama", BaseURL: "http://127.0.0.1:1"}).Ready(context.Background()); err != nil {
		t.Errorf("another server was asked: %v", err)
	}
}
