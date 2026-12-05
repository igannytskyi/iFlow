package ui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/igannytskyi/iflow/internal/agent/llm"
	"github.com/igannytskyi/iflow/internal/agent/models"
	"github.com/igannytskyi/iflow/internal/flow"
)

// Each route chosen in Settings is written to models.json at once, the
// switch it replaced dropped, and the flow configuration is rebuilt the way
// a model choice rebuilds it.
func TestARouteChosenIsSavedAndApplied(t *testing.T) {
	path := filepath.Join(t.TempDir(), "models.json")
	models.SetFile(path)
	defer models.SetFile("")
	if err := os.WriteFile(path, []byte(`{"roles": {"author": "openrouter:a/b"}, "floor_pricing": true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	u := &UI{}
	rebuilds := 0
	u.rebuild = func() (flow.Config, string) { rebuilds++; return flow.Config{}, "" }
	for _, r := range []string{llm.Fastest, models.ByOpenRouter, llm.Cheapest} {
		rebuilds = 0
		u.setRoute(r)
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]any
		if err := json.Unmarshal(b, &got); err != nil {
			t.Fatal(err)
		}
		if got["route"] != r {
			t.Errorf("after choosing %s models.json holds route %v", r, got["route"])
		}
		if _, ok := got["floor_pricing"]; ok {
			t.Errorf("the replaced switch is still written: %s", b)
		}
		if rebuilds == 0 {
			t.Errorf("choosing %s did not rebuild the flow configuration", r)
		}
	}
}
