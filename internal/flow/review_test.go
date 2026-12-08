package flow

import (
	"encoding/json"
	"strings"
	"testing"
)

// Only a blocking finding sends a document back; a major or minor one is
// kept with the review and stops nothing, and the author is handed the
// blocking ones alone.
func TestOnlyABlockingFindingStopsTheWork(t *testing.T) {
	var v review
	if err := json.Unmarshal([]byte(`{"verdict":"insufficient","findings":[{"severity":"major","where":"Risks","finding":"thin"},{"severity":"minor","where":"Summary","finding":"long"}]}`), &v); err != nil {
		t.Fatal(err)
	}
	if !v.sufficient() {
		t.Error("a major finding sent the document back")
	}
	if err := json.Unmarshal([]byte(`{"findings":[{"severity":"major","where":"Risks","finding":"thin"},{"severity":"blocking","where":"FR-2","finding":"names no input"}]}`), &v); err != nil {
		t.Fatal(err)
	}
	if v.sufficient() {
		t.Error("a blocking finding did not stop the work")
	}
	if b := v.blocking(); !strings.Contains(b, "FR-2: names no input") || strings.Contains(b, "thin") {
		t.Errorf("the author was handed %q", b)
	}
}
