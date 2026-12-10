package rex

import (
	"strings"
	"testing"

	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// What a task spent is shown by area and by model, the costliest model
// first, in tokens and money, and the whole.
func TestWhatATaskSpentIsShownByAreaAndModel(t *testing.T) {
	t.Parallel()
	got := spent([]protocol.Cost{
		{Area: 1, Model: "cheap", Input: 1000, Output: 200, CostUSD: 0.01},
		{Area: 4, Model: "dear", Input: 20000, CacheRead: 5000, Output: 3000, CostUSD: 0.5},
		{Area: 4, Model: "cheap", Input: 500, Output: 100, CostUSD: 0.005},
	})
	for _, want := range []string{"1 intent", "4 execution", "25.5k in", "the whole", "$0.515"} {
		if !strings.Contains(got, want) {
			t.Errorf("the costs do not show %q:\n%s", want, got)
		}
	}
	if strings.Index(got, "dear") > strings.Index(got, "  cheap") {
		t.Errorf("the costliest model is not first:\n%s", got)
	}
	if got := spent(nil); !strings.Contains(got, "nothing yet") {
		t.Errorf("nothing spent shows %q", got)
	}
}
