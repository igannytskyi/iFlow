package rex

import (
	"strings"
	"testing"

	"github.com/igannytskyi/iflow/internal/service"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// An intent its folder says stopped in admission stands done up to plan,
// stopped in admission, and not reached past it; a live run tells its own.
func TestAnIntentsAreasStandAsItsFolderSaysWhereNoRunCarriesIt(t *testing.T) {
	t.Parallel()
	got := standings(protocol.Change{Reached: 3, Stopped: 3}, service.State{}, false)
	want := [7]protocol.Status{1: protocol.Done, 2: protocol.Done, 3: protocol.Failed, 4: protocol.Idle, 5: protocol.Idle, 6: protocol.Idle}
	if got != want {
		t.Errorf("the areas stand %v", got)
	}
	var st service.State
	st.Areas[4] = protocol.Working
	if got := standings(protocol.Change{Reached: 3, Stopped: 3}, st, true); got[4] != protocol.Working || got[3] != "" {
		t.Errorf("a live run's areas stand %v", got)
	}
}

// A count of tokens takes at most five cells, so the columns stand.
func TestACountOfTokensTakesAtMostFiveCells(t *testing.T) {
	t.Parallel()
	for n, want := range map[int]string{950: "950", 12_400: "12.4k", 561_400: "561k", 1_700_000: "1.7M", 11_300_000: "11M"} {
		if got := tokens(n); got != want {
			t.Errorf("%d is %q, not %q", n, got, want)
		}
	}
}

// Each area shows its tokens and money, the whole sums them, and each
// model what it spent, the dearest first; no row is wider than the pane.
func TestThePhasesShowWhatEachAreaAndModelSpent(t *testing.T) {
	t.Parallel()
	areas := [7]protocol.Status{1: protocol.Done, 2: protocol.Done, 3: protocol.Working}
	costs := []protocol.Cost{
		{Area: 1, Model: "openrouter/deepseek/flash", Input: 1000, CacheRead: 500, Output: 200, CostUSD: 0.001},
		{Area: 2, Model: "openrouter/deepseek/flash", Input: 10_000, Output: 2_000, CostUSD: 0.004},
		{Area: 2, Model: "anthropic/opus", Input: 20_000, Output: 1_000, CostUSD: 0.05},
		{Area: 5, Actor: "go test", What: "the suite"},
	}
	drawn := plain(phasesDrawn(areas, costs, 40))
	for _, want := range []string{"✓ intent", "1.5k", "$0.001", "● admission", "· execution", "31.5k", "$0.055"} {
		if !strings.Contains(drawn, want) {
			t.Errorf("the pane lacks %q:\n%s", want, drawn)
		}
	}
	if opus, flash := strings.Index(drawn, "opus"), strings.Index(drawn, "flash"); opus < 0 || flash < 0 || opus > flash {
		t.Errorf("the models are not dearest first:\n%s", drawn)
	}
	if strings.Contains(drawn, "go test") {
		t.Errorf("a tool's work is shown as a model's:\n%s", drawn)
	}
	for _, r := range strings.Split(plain(phasesDrawn(areas, costs, 12)), "\n") {
		if n := len([]rune(r)); n > 12 {
			t.Errorf("%q is wider than a pane of 12", r)
		}
	}
	if !strings.Contains(plain(phasesDrawn(areas, nil, 40)), "nothing spent yet") {
		t.Error("an intent that spent nothing does not say so")
	}
}

// Why an intent stopped is shown whole, wrapped to the pane, and cut to
// the rows it is given.
func TestWhyAnIntentStoppedIsWrappedToThePane(t *testing.T) {
	t.Parallel()
	got := strings.Split(plain(whyDrawn("abcdefghij\nkl", 4, 0)), "\n")
	if want := []string{"why it stopped", "abcd", "efgh", "ij", "kl"}; strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("drawn %q", got)
	}
	if got := strings.Split(plain(whyDrawn("abcdefghij\nkl", 4, 3)), "\n"); len(got) != 3 || got[2] != "…" {
		t.Errorf("cut to three rows, drawn %q", got)
	}
}
