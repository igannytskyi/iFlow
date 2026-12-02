package models

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/igannytskyi/iflow/internal/model"
)

// fakeOpenRouter starts a server answering in OpenAI shape that records the
// model field of each request body. Its URL carries "openrouter.ai" as a
// path segment, so a model built from a provider at it is served through
// OpenRouter by openRouter()'s own test.
func fakeOpenRouter(t *testing.T) (base string, field func() string) {
	t.Helper()
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		got = body.Model
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":1,"completion_tokens":1,"cost":0.001}}`))
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/openrouter.ai/v1", func() string { return got }
}

func routeTestConfig(base, route string) Config {
	return Config{
		Providers: map[string]Provider{"openrouter": {Base: base, KeyEnv: "IFLOW_TEST_KEY"}},
		Roles:     Roles{Author: "openrouter:z-ai/glm-5.3-flash", Reviewer: "openrouter:z-ai/glm-5.3-flash", Planner: "openrouter:z-ai/glm-5.3-flash", Executor: "openrouter:z-ai/glm-5.3-flash"},
		Route:     route,
	}
}

func ask(t *testing.T, m model.Model) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, _, err := m.Ask(ctx, "sys", "hi"); err != nil {
		t.Fatal(err)
	}
}

// Each route reaches OpenRouter as its suffix, and a model built keeps the
// route it was built with, whatever is chosen after.
func TestEachRouteIsAskedForByItsSuffix(t *testing.T) {
	base, field := fakeOpenRouter(t)
	SetFile(filepath.Join(t.TempDir(), "models.json"))
	defer SetFile("")
	t.Setenv("IFLOW_TEST_KEY", "k")
	var built []model.Model
	for _, route := range []string{model.Cheapest, model.Fastest, ByOpenRouter, ""} {
		c := routeTestConfig(base, route)
		md, err := c.Model(c.Roles.Author, "low")
		if err != nil {
			t.Fatal(err)
		}
		built = append(built, md)
	}
	for i, want := range []string{"z-ai/glm-5.3-flash:floor", "z-ai/glm-5.3-flash:nitro", "z-ai/glm-5.3-flash", "z-ai/glm-5.3-flash:floor"} {
		ask(t, built[i])
		if got := field(); got != want {
			t.Errorf("route %d sent %q, want %q", i, got, want)
		}
	}
}

// A models.json from before the route keeps what its floor switch said;
// one with neither takes the cheapest; choosing a route drops the switch.
func TestTheRouteIsReadFromWhatTheFileSays(t *testing.T) {
	for _, c := range []struct {
		body, want string
	}{
		{`"floor_pricing": true`, model.Cheapest},
		{`"floor_pricing": false`, ByOpenRouter},
		{`"route": "fastest", "floor_pricing": true`, model.Fastest},
		{`"budget_usd": 2`, model.Cheapest},
	} {
		path := filepath.Join(t.TempDir(), "models.json")
		if err := os.WriteFile(path, []byte(`{"roles": {"author": "openrouter:a/b"}, `+c.body+`}`), 0o644); err != nil {
			t.Fatal(err)
		}
		SetFile(path)
		m, err := Load()
		SetFile("")
		if err != nil {
			t.Fatal(err)
		}
		if got := m.RouteOf(); got != c.want {
			t.Errorf("%s reads as route %q, want %q", c.body, got, c.want)
		}
		m.SetRoute(model.Fastest)
		b, _ := json.Marshal(m)
		var saved map[string]any
		_ = json.Unmarshal(b, &saved)
		if _, ok := saved["floor_pricing"]; ok || saved["route"] != model.Fastest {
			t.Errorf("a route chosen is saved as %s", b)
		}
	}
}
