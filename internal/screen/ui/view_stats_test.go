package ui

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/igannytskyi/iflow/internal/agent/llm"
	"github.com/igannytskyi/iflow/internal/agent/models"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/screen/workspace"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// shownFigures is the figures a person reads off the statistics, by the
// name each is shown under: what the window lays out, read back.
func shownFigures(lines [][2]string) map[string]string {
	out := map[string]string{}
	for _, l := range lines {
		out[l[0]] = l[1]
	}
	return out
}

// CR-023-05: a task with cost records shows the four figures apart, each
// the sum of its field; a figure with nothing recorded for it shows zero.
func TestATaskWithCostRecordsShowsTheFourFiguresApart(t *testing.T) {
	shown := shownFigures(taskTokenFigures([]artifact.Cost{
		{Input: 100, CacheRead: 50, CacheWrite: 20, Output: 30},
		{Input: 10, CacheRead: 5, Output: 3},
	}, false, protocol.Usage{}))
	for _, want := range []struct {
		name string
		n    int
	}{
		{protocol.TokensFresh, 110},
		{protocol.TokensCacheRead, 55},
		{protocol.TokensCacheWrite, 20},
		{protocol.TokensOut, 33},
	} {
		if got := shown[want.name]; got != tokens(want.n) {
			t.Errorf("the task shows %s %q, not the sum of that field %q", want.name, got, tokens(want.n))
		}
	}
	// A figure with nothing recorded for it shows zero, as its own figure.
	zero := shownFigures(taskTokenFigures([]artifact.Cost{{Input: 7, CacheRead: 2, Output: 1}}, false, protocol.Usage{}))
	if got := zero[protocol.TokensCacheWrite]; got != tokens(0) {
		t.Errorf("a figure with nothing recorded for it shows %q, not zero", got)
	}
}

// CR-023-06: a running task's figures are its live spent figures, the cache
// write among them read from that same running spend and not from the
// records, and they equal the records kept for the same work.
func TestARunningTasksFiguresAreItsLiveSpentOnes(t *testing.T) {
	// The records kept so far say nothing of the cache write; the running
	// spend does.
	records := []artifact.Cost{{Input: 10, CacheRead: 20, Output: 3}}
	spent := protocol.Usage{Input: 10, CacheRead: 20, CacheWrite: 7, Output: 3}
	running := shownFigures(taskTokenFigures(records, true, spent))
	if got := running[protocol.TokensCacheWrite]; got != tokens(7) {
		t.Errorf("a running task shows cache write %q, not the 7 its live spend holds", got)
	}
	// Once the work is kept, the records show the same figures.
	kept := shownFigures(taskTokenFigures([]artifact.Cost{{Input: 10, CacheRead: 20, CacheWrite: 7, Output: 3}}, false, protocol.Usage{}))
	for name, got := range running {
		if kept[name] != got {
			t.Errorf("the live figure %s shows %q, the records kept for the same work show %q", name, got, kept[name])
		}
	}
}

// CR-023-07: the total is labelled as read across the task's turns and
// equals the three read figures plus output.
func TestTheTokenTotalIsEveryTurnsRead(t *testing.T) {
	shown := shownFigures(taskTokenFigures([]artifact.Cost{{Input: 10, CacheRead: 100, CacheWrite: 4, Output: 8}}, false, protocol.Usage{}))
	total, ok := shown[protocol.TokensRead]
	if !ok {
		t.Fatalf("no total is shown: %v", shown)
	}
	if !strings.Contains(strings.ToLower(protocol.TokensRead), "read") {
		t.Errorf("the total is labelled %q, which does not say it counts every turn's read", protocol.TokensRead)
	}
	if want := tokens(10 + 100 + 4 + 8); total != want {
		t.Errorf("the total shows %q, not fresh input, cache read and cache write together plus output %q", total, want)
	}
}

// CR-023-08: a task with no records and not running shows — against each of
// the four figures rather than zero.
func TestATaskWithNoRecordsAndNotRunningShowsDash(t *testing.T) {
	shown := shownFigures(taskTokenFigures(nil, false, protocol.Usage{}))
	for _, name := range []string{protocol.TokensFresh, protocol.TokensCacheRead, protocol.TokensCacheWrite, protocol.TokensOut} {
		if got, ok := shown[name]; !ok || got != "—" {
			t.Errorf("a task with no records and not running shows %s %q, not —", name, got)
		}
	}
}

// CR-023-09: a record whose cache read is larger than its fresh input shows
// both as recorded.
func TestARecordWithCacheReadLargerThanFreshInputShowsBoth(t *testing.T) {
	shown := shownFigures(taskTokenFigures([]artifact.Cost{{Input: 5, CacheRead: 500, Output: 3}}, false, protocol.Usage{}))
	if shown[protocol.TokensFresh] != tokens(5) || shown[protocol.TokensCacheRead] != tokens(500) {
		t.Errorf("fresh input and cache read show %q and %q, not both as recorded",
			shown[protocol.TokensFresh], shown[protocol.TokensCacheRead])
	}
}

// CR-023-10: a project's statistics show the four figures apart, each the
// sum of that field over its tasks and agreeing with what the tasks show.
func TestTheProjectsFiguresAreTheSumOverItsTasks(t *testing.T) {
	tasks := []*workspace.Change{
		{Change: &artifact.Change{Dir: "one"}, Spent: artifact.Cost{Input: 10, CacheRead: 100, CacheWrite: 4, Output: 8}},
		{Change: &artifact.Change{Dir: "two"}, Spent: artifact.Cost{Input: 5, CacheRead: 50, CacheWrite: 2, Output: 4}},
	}
	project := shownFigures(projectTokenFigures(&workspace.Workspace{Changes: tasks}))
	for name, want := range map[string]int{
		protocol.TokensFresh:      15,
		protocol.TokensCacheRead:  150,
		protocol.TokensCacheWrite: 6,
		protocol.TokensOut:        12,
	} {
		if got := project[name]; got != tokens(want) {
			t.Errorf("the project shows %s %q, not the sum over its tasks %q", name, got, tokens(want))
		}
	}
	// Each task shows its own field, and the project is their sum: the two
	// agree.
	for _, c := range tasks {
		one := shownFigures(taskTokenFigures([]artifact.Cost{c.Spent}, false, protocol.Usage{}))
		if one[protocol.TokensFresh] != tokens(c.Spent.Input) {
			t.Errorf("a task shows fresh input %q, not its own %q", one[protocol.TokensFresh], tokens(c.Spent.Input))
		}
	}
}

// pricedSettings points the real price settings — the models.json the estate
// reads through models.SetFile — at a file of its own, holding the prices
// given for the deepseek provider. Every test that judges a rate reads the
// settings this way, never a stand-in for them.
func pricedSettings(t *testing.T, prices map[string]llm.Price) {
	t.Helper()
	models.SetFile(filepath.Join(t.TempDir(), "models.json"))
	t.Cleanup(func() { models.SetFile("") })
	cfg := models.Default()
	cfg.Providers = map[string]models.Provider{"deepseek": {Prices: prices}}
	cfg.Roles = models.Roles{}
	if err := cfg.Save(); err != nil {
		t.Fatalf("writing the price settings: %v", err)
	}
}

// runName is the name a run writes for a model, as the record cites it.
func runName(provider, model string) string {
	return llm.OpenAI{Provider: provider, Model: model}.Name()
}

// partOf is one part of the tokens-and-money lines by the name it is shown
// under.
func partOf(t *testing.T, b billed, name string) tokenPart {
	t.Helper()
	for _, p := range b.Parts {
		if p.Name == name {
			return p
		}
	}
	t.Fatalf("the panel shows no part named %q: %+v", name, b.Parts)
	return tokenPart{}
}

// CR-024-01: the tokens read stand as fresh input, input read from cache and
// input written to cache; output stands apart; the handover is named as the
// part the framework wrote and the rest as the agents' own conversation and
// the files they read; and no line says any of it was unpaid.
func TestThePanelNamesTheTokensReadAndWhatTheFrameworkHanded(t *testing.T) {
	pricedSettings(t, map[string]llm.Price{"deepseek-chat": {In: 1, Cached: 0.1, Out: 3}})
	b := billedParts([]artifact.Cost{{
		Model: runName("deepseek", "deepseek-chat"), Handed: 60,
		Input: 100, CacheRead: 50, CacheWrite: 20, Output: 30,
	}}, false, protocol.Usage{})
	for _, want := range []struct {
		name string
		n    int
	}{
		{protocol.TokensFresh, 100},
		{protocol.TokensCacheRead, 50},
		{protocol.TokensCacheWrite, 20},
		{protocol.TokensOut, 30},
	} {
		if got := partOf(t, b, want.name).Tokens; got != tokens(want.n) {
			t.Errorf("the panel shows %s %q, not its own count %q", want.name, got, tokens(want.n))
		}
	}

	// The handover is the framework's part, and the rest the agents' own.
	if name := strings.ToLower(b.Handed.Name); !strings.Contains(name, "framework") {
		t.Errorf("the handover is named %q, which does not say the framework wrote it", b.Handed.Name)
	}
	if name := strings.ToLower(b.Own.Name); !strings.Contains(name, "agent") {
		t.Errorf("the rest of the read is named %q, which does not say it is the agents' own conversation and the files they read", b.Own.Name)
	}
	// The rest of the read is what the handover did not write.
	if want := tokens(100 + 50 + 20 - 60); b.Own.Tokens != want {
		t.Errorf("the agents' own tokens show %q, not the read less the handover %q", b.Own.Tokens, want)
	}

	// No line says any of it was unread or unpaid.
	all := append(append([]tokenPart{}, b.Parts...), b.Handed, b.Own, b.Charged)
	for _, p := range all {
		text := strings.ToLower(p.Name + " · " + p.Note)
		if strings.Contains(text, "unpaid") || strings.Contains(text, "unread") {
			t.Errorf("a line says tokens were unread or unpaid: %q", p.Name+" · "+p.Note)
		}
	}
}

// CR-024-02: the total the provider charged stands in the panel whether its
// parts are priced or not.
func TestThePanelShowsTheProviderChargeWhetherPartsArePriced(t *testing.T) {
	pricedSettings(t, map[string]llm.Price{"deepseek-chat": {In: 1, Cached: 0.1, Out: 3}})
	priced := billedParts([]artifact.Cost{{
		Model: runName("deepseek", "deepseek-chat"), Input: 1000, Output: 10, CostUSD: 0.25,
	}}, false, protocol.Usage{})
	if caught := priced.Charged.Money; caught != money(0.25) {
		t.Errorf("the charge stands as %q, not the total the provider took %q", caught, money(0.25))
	}

	// The model has no price at all: its parts show no money, and the charge
	// the provider took still stands.
	unpriced := billedParts([]artifact.Cost{{
		Model: runName("deepseek", "no-such-model"), Input: 1000, Output: 10, CostUSD: 0.25,
	}}, false, protocol.Usage{})
	if caught := unpriced.Charged.Money; caught != money(0.25) {
		t.Errorf("with unpriced parts the charge stands as %q, not %q", caught, money(0.25))
	}
}

// CR-024-03: each part whose rate the settings list is shown with money at
// the rate of the model that spent it; input written to cache is shown as
// tokens with no money.
func TestEachPartIsPricedAtTheRateOfTheModelThatSpentIt(t *testing.T) {
	pricedSettings(t, map[string]llm.Price{"deepseek-chat": {In: 1, Cached: 0.1, Out: 3}})
	b := billedParts([]artifact.Cost{{
		Model: runName("deepseek", "deepseek-chat"),
		Input: 1000, CacheRead: 2000, CacheWrite: 500, Output: 3000,
	}}, false, protocol.Usage{})

	if got, want := partOf(t, b, protocol.TokensFresh), money(1000*1.0/1e6); got.Money != want {
		t.Errorf("fresh input shows money %q, not its model's input rate %q", got.Money, want)
	}
	if got, want := partOf(t, b, protocol.TokensCacheRead), money(2000*0.1/1e6); got.Money != want {
		t.Errorf("input read from cache shows money %q, not its model's cache-read rate %q", got.Money, want)
	}
	if got, want := partOf(t, b, protocol.TokensOut), money(3000*3.0/1e6); got.Money != want {
		t.Errorf("output shows money %q, not its model's output rate %q", got.Money, want)
	}
	if got := partOf(t, b, protocol.TokensCacheWrite); got.Money != "" {
		t.Errorf("input written to cache shows money %q, not tokens with no money", got.Money)
	}
}

// CR-024-04: a part whose rate the settings do not list stands as tokens
// with no money, and the other parts keep their money.
func TestAPartWithoutItsRateShowsTokensAndNoMoney(t *testing.T) {
	// The settings list input and output, and no cache-read price.
	pricedSettings(t, map[string]llm.Price{"deepseek-chat": {In: 1, Out: 3}})
	b := billedParts([]artifact.Cost{{
		Model: runName("deepseek", "deepseek-chat"),
		Input: 1000, CacheRead: 2000, Output: 3000,
	}}, false, protocol.Usage{})

	if got := partOf(t, b, protocol.TokensCacheRead); got.Money != "" {
		t.Errorf("input read from cache shows money %q with no cache-read rate listed", got.Money)
	}
	if got, want := partOf(t, b, protocol.TokensFresh).Money, money(1000*1.0/1e6); got != want {
		t.Errorf("fresh input shows money %q, not its listed rate %q", got, want)
	}
	if got, want := partOf(t, b, protocol.TokensOut).Money, money(3000*3.0/1e6); got != want {
		t.Errorf("output shows money %q, not its listed rate %q", got, want)
	}
}

// CR-024-05: where the settings list no price for the model a record names,
// that record's parts stand as tokens with no money, and the total the
// provider charged still stands.
func TestAModelWithNoPriceLeavesItsPartsUnpricedAndKeepsTheCharge(t *testing.T) {
	pricedSettings(t, nil)
	b := billedParts([]artifact.Cost{{
		Model: runName("deepseek", "no-such-model"),
		Input: 1000, CacheRead: 2000, CacheWrite: 100, Output: 3000, CostUSD: 0.25,
	}}, false, protocol.Usage{})

	for _, p := range b.Parts {
		if p.Money != "" {
			t.Errorf("%s shows money %q for a model with no price at all", p.Name, p.Money)
		}
	}
	if caught := b.Charged.Money; caught != money(0.25) {
		t.Errorf("the charge stands as %q, not the total the provider took %q", caught, money(0.25))
	}
}

// CR-024-06: a task whose records name more than one model has each record
// priced at its own model's rate, the parts summed over the records; a part
// fed by a record without a price shows no money and says it is unpriced.
func TestEachRecordIsPricedAtItsOwnModelAndUnpricedPartsSaySo(t *testing.T) {
	pricedSettings(t, map[string]llm.Price{
		"deepseek-chat":   {In: 1, Cached: 0.1, Out: 3},
		"deepseek-reason": {In: 2, Cached: 0.2, Out: 4},
	})
	one, two := runName("deepseek", "deepseek-chat"), runName("deepseek", "deepseek-reason")
	b := billedParts([]artifact.Cost{
		{Model: one, Input: 1000, CacheRead: 100, Output: 100},
		{Model: two, Input: 500, CacheRead: 50, Output: 200},
	}, false, protocol.Usage{})

	if got := partOf(t, b, protocol.TokensFresh); got.Tokens != tokens(1500) {
		t.Errorf("fresh input shows %q, not the sum over the records %q", got.Tokens, tokens(1500))
	}
	if got, want := partOf(t, b, protocol.TokensFresh).Money, money((1000*1.0+500*2.0)/1e6); got != want {
		t.Errorf("fresh input shows money %q, not each record at its own model's rate %q", got, want)
	}
	if got, want := partOf(t, b, protocol.TokensOut).Money, money((100*3.0+200*4.0)/1e6); got != want {
		t.Errorf("output shows money %q, not each record at its own model's rate %q", got, want)
	}

	// One record's model has no price: the parts it feeds show no money and
	// say they are unpriced, and the parts it does not feed keep their money.
	unpriced := billedParts([]artifact.Cost{
		{Model: one, Input: 1000, CacheRead: 100, Output: 100},
		{Model: runName("deepseek", "no-such-model"), Input: 500, Output: 200, CostUSD: 0.1},
	}, false, protocol.Usage{})

	fresh := partOf(t, unpriced, protocol.TokensFresh)
	if fresh.Money != "" {
		t.Errorf("the part fed by the unpriced record shows money %q, not none", fresh.Money)
	}
	if !strings.Contains(strings.ToLower(fresh.Note), "unpriced") {
		t.Errorf("the part fed by the unpriced record does not say it is unpriced: %q", fresh.Note)
	}
	// Cache read is fed by the priced record alone: it keeps its money.
	if got, want := partOf(t, unpriced, protocol.TokensCacheRead).Money, money(100*0.1/1e6); got != want {
		t.Errorf("a part the unpriced record does not feed shows money %q, not its own priced rate %q", got, want)
	}
}

// CR-024-07: a task whose costs hold no handover states the same tokens and
// money lines, and its handover line says the framework handed nothing.
func TestATaskWithoutHandoverSaysTheFrameworkHandedNothing(t *testing.T) {
	pricedSettings(t, map[string]llm.Price{"deepseek-chat": {In: 1, Cached: 0.1, Out: 3}})
	model := runName("deepseek", "deepseek-chat")
	withHand := billedParts([]artifact.Cost{{Model: model, Handed: 50, Input: 100, CacheRead: 10, Output: 5, CostUSD: 0.2}}, false, protocol.Usage{})
	none := billedParts([]artifact.Cost{{Model: model, Input: 100, CacheRead: 10, Output: 5, CostUSD: 0.2}}, false, protocol.Usage{})

	for _, name := range []string{protocol.TokensFresh, protocol.TokensCacheRead, protocol.TokensCacheWrite, protocol.TokensOut} {
		a, b := partOf(t, withHand, name), partOf(t, none, name)
		if a.Tokens != b.Tokens || a.Money != b.Money {
			t.Errorf("with no handover %s shows %q %q, not the same as any other task %q %q", name, b.Tokens, b.Money, a.Tokens, a.Money)
		}
	}
	if none.Charged.Money != withHand.Charged.Money {
		t.Errorf("with no handover the charge shows %q, not %q", none.Charged.Money, withHand.Charged.Money)
	}

	if none.Handed.Tokens != tokens(0) {
		t.Errorf("with no handover the handover line shows %q tokens, not none", none.Handed.Tokens)
	}
	if !strings.Contains(strings.ToLower(none.Handed.Note), "nothing") {
		t.Errorf("the handover line %q does not say the framework handed nothing", none.Handed.Name+" · "+none.Handed.Note)
	}
}

// CR-024-08: while a task is being carried, every figure of its tokens and
// money, input written to cache included, is read from the running spend,
// not from its records.
func TestARunningTasksFiguresComeFromItsRunningSpend(t *testing.T) {
	pricedSettings(t, map[string]llm.Price{"deepseek-chat": {In: 1, Cached: 0.1, Out: 3}})
	model := runName("deepseek", "deepseek-chat")
	records := []artifact.Cost{{Model: model, Input: 1, CacheRead: 2, CacheWrite: 3, Output: 4, CostUSD: 0.01}}
	spent := protocol.Usage{Model: model, Input: 10, CacheRead: 20, CacheWrite: 7, Output: 30, CostUSD: 0.5}
	b := billedParts(records, true, spent)

	for _, want := range []struct {
		name string
		n    int
	}{
		{protocol.TokensFresh, spent.Input},
		{protocol.TokensCacheRead, spent.CacheRead},
		{protocol.TokensCacheWrite, spent.CacheWrite},
		{protocol.TokensOut, spent.Output},
	} {
		if got := partOf(t, b, want.name).Tokens; got != tokens(want.n) {
			t.Errorf("a running task shows %s %q, not the running spend's %q", want.name, got, tokens(want.n))
		}
	}
	if got, want := partOf(t, b, protocol.TokensFresh).Money, money(float64(spent.Input)*1.0/1e6); got != want {
		t.Errorf("a running task's fresh input shows money %q, not the running spend's rate %q", got, want)
	}
	if got, want := partOf(t, b, protocol.TokensOut).Money, money(float64(spent.Output)*3.0/1e6); got != want {
		t.Errorf("a running task's output shows money %q, not the running spend's rate %q", got, want)
	}
	if got, want := b.Charged.Money, money(spent.CostUSD); got != want {
		t.Errorf("a running task's charge shows %q, not the running spend's %q", got, want)
	}
}
