package ui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/igannytskyi/iflow/internal/agent/llm"
	"github.com/igannytskyi/iflow/internal/agent/models"
)

// Each route chosen in Settings is written to models.json at once, the
// switch it replaced dropped, and the service asked again what the next
// task is carried with, the way a model choice asks.
func TestARouteChosenIsSavedAndApplied(t *testing.T) {
	path := filepath.Join(t.TempDir(), "models.json")
	models.SetFile(path)
	defer models.SetFile("")
	if err := os.WriteFile(path, []byte(`{"roles": {"author": "openrouter:a/b"}, "floor_pricing": true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	u := testUI(t, nil)
	for _, r := range []string{llm.Fastest, models.ByOpenRouter, llm.Cheapest} {
		u.here().carriedWith.Store(nil)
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
		if !askedAgain(u) {
			t.Errorf("choosing %s did not ask the service what the next task is carried with", r)
		}
	}
}
