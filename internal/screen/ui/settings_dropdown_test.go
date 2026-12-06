package ui

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/igannytskyi/iflow/internal/agent/models"
)

// dropdownModelsFile points the choice of models at a file of the test's
// own, and restores the seam when the test ends.
func dropdownModelsFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "models.json")
	models.SetFile(path)
	t.Cleanup(func() { models.SetFile("") })
	return path
}

func dropdownStore(t *testing.T, cfg models.Config) {
	t.Helper()
	if err := cfg.Save(); err != nil {
		t.Fatalf("writing models.json: %v", err)
	}
}

func dropdownLoad(t *testing.T) models.Config {
	t.Helper()
	cfg, err := models.Load()
	if err != nil {
		t.Fatalf("reading models.json: %v", err)
	}
	return cfg
}

// TestTheListDividedBySourceHoldsEveryOfferedModelOnce judges CR-067-04:
// every offered model is in a role's list exactly once, under the heading of
// its source, with OpenRouter before Claude Code before Other.
func TestTheListDividedBySourceHoldsEveryOfferedModelOnce(t *testing.T) {
	order := []string{"OpenRouter", "Claude Code", "Other"}
	headingOf := func(spec string) string {
		switch {
		case strings.HasPrefix(spec, "openrouter:"):
			return "OpenRouter"
		case strings.HasPrefix(spec, "claude-code:"):
			return "Claude Code"
		}
		return "Other"
	}
	headingsRun := func(list []modelOption) []string {
		var got []string
		for _, o := range list {
			if len(got) == 0 || got[len(got)-1] != o.Heading {
				got = append(got, o.Heading)
			}
		}
		return got
	}
	headingsPresent := func(list []modelOption) []string {
		has := map[string]bool{}
		for _, o := range list {
			has[o.Heading] = true
		}
		var out []string
		for _, h := range order {
			if has[h] {
				out = append(out, h)
			}
		}
		return out
	}
	checkOrder := func(list []modelOption, why string) {
		if got, expect := headingsRun(list), headingsPresent(list); !slices.Equal(got, expect) {
			t.Errorf("CR-067-04: %s: the headings run %q, want %q", why, got, expect)
		}
	}

	base := modelList("", false)
	if len(base) == 0 {
		t.Fatal("CR-067-04: no model is offered")
	}
	offered := make(map[string]bool, len(models.Catalogue))
	for _, c := range models.Catalogue {
		offered[c.Spec] = true
	}
	seen := map[string]int{}
	for _, o := range base {
		if o.Spec == "" {
			t.Errorf("CR-067-04: a list without None offers an empty spec")
		}
		if !offered[o.Spec] {
			t.Errorf("CR-067-04: the list offers %q, which is not among the models offered", o.Spec)
		}
		seen[o.Spec]++
		if seen[o.Spec] > 1 {
			t.Errorf("CR-067-04: the offered model %q appears %d times", o.Spec, seen[o.Spec])
		}
		if h := headingOf(o.Spec); o.Heading != h {
			t.Errorf("CR-067-04: %q names %q but is under %q", o.Spec, h, o.Heading)
		}
	}
	for _, c := range models.Catalogue {
		if seen[c.Spec] != 1 {
			t.Errorf("CR-067-04: the offered model %q appears %d times, want once", c.Spec, seen[c.Spec])
		}
	}
	checkOrder(base, "the list of every offered model")

	// A spec in the catalogue that is also the one chosen appears once,
	// under the heading of its own source.
	if len(models.Catalogue) > 0 {
		also := models.Catalogue[0].Spec
		n := 0
		for _, o := range modelList(also, false) {
			if o.Spec == also {
				n++
				if h := headingOf(also); o.Heading != h {
					t.Errorf("CR-067-04: the chosen %q is under %q, want %q", also, o.Heading, h)
				}
			}
		}
		if n != 1 {
			t.Errorf("CR-067-04: the chosen %q appears %d times, want once", also, n)
		}
	}

	for _, tt := range []struct {
		spec    string
		heading string
	}{
		{"openrouter:x/y", "OpenRouter"},
		{"claude-code:zzz", "Claude Code"},
		{"deepseek:x/y", "Other"},
		{"nocolon", "Other"},
	} {
		list := modelList(tt.spec, false)
		n := 0
		for _, o := range list {
			if o.Spec == "" {
				t.Errorf("CR-067-04: a list without None offers an empty spec")
			}
			if o.Spec == tt.spec {
				n++
				if o.Heading != tt.heading {
					t.Errorf("CR-067-04: the hand-set %q is under %q, want %q", tt.spec, o.Heading, tt.heading)
				}
			}
		}
		if n != 1 {
			t.Errorf("CR-067-04: the hand-set %q appears %d times, want once", tt.spec, n)
		}
		checkOrder(list, "the list for the hand-set "+tt.spec)
	}
}

// TestTheTriggerNamesTheChosenModelsLabelAndPrice judges CR-067-05: a
// dropdown names an offered model's label and price, a model it does not
// offer as it stands, and an unset role as None.
func TestTheTriggerNamesTheChosenModelsLabelAndPrice(t *testing.T) {
	base := modelList("", false)
	var offered modelOption
	for _, o := range base {
		if o.Spec != "" && o.Label != "" && o.Price != "" {
			offered = o
			break
		}
	}
	if offered.Spec == "" {
		t.Fatal("CR-067-05: no offered model carries a label and price")
	}
	shown := modelLabel(offered.Spec)
	if !strings.Contains(shown, offered.Label) {
		t.Errorf("CR-067-05: the trigger %q does not name the label %q", shown, offered.Label)
	}
	if !strings.Contains(shown, offered.Price) {
		t.Errorf("CR-067-05: the trigger %q does not name the price %q", shown, offered.Price)
	}

	const unoffered = "openrouter:test/dropdown-not-offered"
	for _, o := range base {
		if o.Spec == unoffered {
			t.Fatalf("CR-067-05: the test's unoffered spec %q is offered", unoffered)
		}
	}
	if shown := modelLabel(unoffered); shown != unoffered {
		t.Errorf("CR-067-05: an unoffered model reads %q, want %q as it stands", shown, unoffered)
	}

	if shown := modelLabel(""); shown != "None" {
		t.Errorf("CR-067-05: an unset role reads %q, want None", shown)
	}
}

// TestPressingAModelKeepsItAndAsksAgain judges CR-067-06: a
// trigger opens its role's list, an item's press closes it, keeps the spec
// in models.json and asks the service again what the next task is carried with.
func TestPressingAModelKeepsItAndAsksAgain(t *testing.T) {
	dropdownModelsFile(t)
	cfg := models.Default()
	cfg.Roles.Planner = ""
	dropdownStore(t, cfg)

	u := testUI(t, nil, exampleDir(t))
	u.preferring = true
	draw(u)
	u.here().carriedWith.Store(nil) // what the service says, asked for again only after a choice is kept

	u.clicks.of("model/open/planner").Click()
	draw(u)
	if u.openList != "planner" {
		t.Fatalf("CR-067-06: pressing the planner's trigger opens %q, want planner", u.openList)
	}
	const spec = "openrouter:z-ai/glm-5.3"
	if !slices.Contains(controls(u, "model/pick/planner/"), "model/pick/planner/"+spec) {
		t.Fatalf("CR-067-06: the open planner list does not lay out %q: %v", spec, controls(u, "model/pick/planner/"))
	}

	u.clicks.of("model/pick/planner/" + spec).Click()
	draw(u)
	if u.openList != "" {
		t.Errorf("CR-067-06: picking leaves the planner's list open as %q", u.openList)
	}
	if got := dropdownLoad(t).Roles.Planner; got != spec {
		t.Errorf("CR-067-06: models.json holds planner %q, want %q", got, spec)
	}
	if !askedAgain(u) {
		t.Errorf("CR-067-06: picking did not ask the service again what the next task is carried with")
	}
}

// TestOnlyOneListIsOpenAndOpeningDoesNotWrite judges CR-067-07: opening
// another role's list closes the first, pressing the open one's trigger
// closes it, and no trigger writes models.json.
func TestOnlyOneListIsOpenAndOpeningDoesNotWrite(t *testing.T) {
	path := dropdownModelsFile(t)
	dropdownStore(t, models.Default())

	u := testUI(t, nil, exampleDir(t))
	u.preferring = true
	draw(u)

	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("CR-067-07: reading models.json before the presses: %v", err)
	}

	u.clicks.of("model/open/planner").Click()
	draw(u)
	if u.openList != "planner" {
		t.Fatalf("CR-067-07: the planner's trigger opened %q", u.openList)
	}
	u.clicks.of("model/open/executor").Click()
	draw(u)
	if u.openList != "executor" {
		t.Errorf("CR-067-07: after the executor's trigger the open list is %q, want executor", u.openList)
	}
	if left := controls(u, "model/pick/planner/"); len(left) != 0 {
		t.Errorf("CR-067-07: the planner's items are still laid out: %v", left)
	}
	if items := controls(u, "model/pick/executor/"); len(items) == 0 {
		t.Error("CR-067-07: the executor's items are not laid out")
	}

	u.clicks.of("model/open/executor").Click()
	draw(u)
	if u.openList != "" {
		t.Errorf("CR-067-07: pressing the open trigger left the list open as %q", u.openList)
	}

	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("CR-067-07: reading models.json after the presses: %v", err)
	}
	if !bytes.Equal(before, after) {
		t.Errorf("CR-067-07: opening and closing lists wrote models.json: before %s, after %s", before, after)
	}
}

// TestTheStrongerExecutorsListBeginsWithNoneAndPickingItUnsetsIt judges
// CR-067-08: the stronger executor's list begins with a single None before
// any heading, no other role's list offers None, and picking None leaves it
// unset.
func TestTheStrongerExecutorsListBeginsWithNoneAndPickingItUnsetsIt(t *testing.T) {
	stronger := modelList("", true)
	if len(stronger) == 0 {
		t.Fatal("CR-067-08: the stronger executor's list is empty")
	}
	if stronger[0].Spec != "" || stronger[0].Label != "None" || stronger[0].Heading != "" {
		t.Errorf("CR-067-08: the stronger executor's list begins %+v, want None before any heading", stronger[0])
	}
	nones := 0
	for _, o := range stronger {
		if o.Spec == "" {
			nones++
		}
	}
	if nones != 1 {
		t.Errorf("CR-067-08: the stronger executor's list holds %d None choices, want one", nones)
	}
	for _, o := range modelList("", false) {
		if o.Spec == "" {
			t.Errorf("CR-067-08: a role other than the stronger executor offers None")
		}
	}

	dropdownModelsFile(t)
	cfg := models.Default()
	cfg.Roles.Stronger = "openrouter:z-ai/glm-5.3"
	dropdownStore(t, cfg)

	u := testUI(t, nil, exampleDir(t))
	u.preferring = true
	draw(u)
	u.here().carriedWith.Store(nil) // what the service says, asked for again only after a choice is kept

	u.clicks.of("model/open/stronger").Click()
	draw(u)
	if u.openList != "stronger" {
		t.Fatalf("CR-067-08: pressing the stronger executor's trigger opens %q, want stronger", u.openList)
	}
	if !slices.Contains(controls(u, "model/pick/stronger/"), "model/pick/stronger/none") {
		t.Fatalf("CR-067-08: the stronger executor's None is not laid out: %v", controls(u, "model/pick/stronger/"))
	}

	u.clicks.of("model/pick/stronger/none").Click()
	draw(u)
	if got := dropdownLoad(t).Roles.Stronger; got != "" {
		t.Errorf("CR-067-08: picking None left the stronger executor as %q, want unset", got)
	}
	if !askedAgain(u) {
		t.Errorf("CR-067-08: picking None did not ask the service again what the next task is carried with")
	}
}

// TestTheEffortPressIsKeptAndAsksAgain judges CR-067-09: pressing high in a
// role's row keeps that effort in models.json and asks the service again
// what the next task is carried with.
func TestTheEffortPressIsKeptAndAsksAgain(t *testing.T) {
	dropdownModelsFile(t)
	cfg := models.Default()
	cfg.Effort.Planner = "low"
	dropdownStore(t, cfg)

	u := testUI(t, nil, exampleDir(t))
	u.preferring = true
	draw(u)
	u.here().carriedWith.Store(nil) // what the service says, asked for again only after a choice is kept

	u.clicks.of("effort/planner/high").Click()
	draw(u)
	if got := dropdownLoad(t).Effort.Planner; got != "high" {
		t.Errorf("CR-067-09: models.json holds planner effort %q, want high", got)
	}
	if !askedAgain(u) {
		t.Errorf("CR-067-09: pressing high did not ask the service again what the next task is carried with")
	}
}

// TestTheModelsGroupShowsTheReadFailureAndOffersNoList judges CR-067-10:
// an unreadable models.json paints the panel's failure form, opens no role's
// list, and leaves the other groups drawn.
func TestTheModelsGroupShowsTheReadFailureAndOffersNoList(t *testing.T) {
	path := dropdownModelsFile(t)
	if err := os.WriteFile(path, []byte("this does not read as a choice of models"), 0o644); err != nil {
		t.Fatalf("CR-067-10: writing the malformed models.json: %v", err)
	}

	u := testUI(t, nil, exampleDir(t))
	u.preferring = true
	draw(u)

	if opened := controls(u, "model/open/"); len(opened) != 0 {
		t.Errorf("CR-067-10: a list can still be opened: %v", opened)
	}
	if !slices.Contains(controls(u, "theme/"), "theme/light") {
		t.Errorf("CR-067-10: the Appearance group is not drawn beside the failure: %v", controls(u, "theme/"))
	}
}

// TestAFailedSaveIsNotedAndTheFileKeepsItsModel judges CR-067-11: a pick
// that cannot be written is shown in the panel's note, applies nothing,
// asks the service nothing, and the next frame's file still holds the old model.
func TestAFailedSaveIsNotedAndTheFileKeepsItsModel(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("CR-067-11: root can write into a read-only directory")
	}

	path := dropdownModelsFile(t)
	const kept = "openrouter:x/y"
	cfg := models.Default()
	cfg.Roles.Planner = kept
	dropdownStore(t, cfg)

	u := testUI(t, nil, exampleDir(t))
	u.preferring = true
	draw(u)
	u.here().carriedWith.Store(nil) // what the service says, asked for again only after a choice is kept

	dir := filepath.Dir(path)
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatalf("CR-067-11: making the directory read-only: %v", err)
	}
	defer func() { _ = os.Chmod(dir, 0o755) }()

	draw(u)
	u.clicks.of("model/open/planner").Click()
	draw(u)
	if u.openList != "planner" {
		t.Fatalf("CR-067-11: the planner's list reads but does not open: %q", u.openList)
	}

	var pick string
	for _, key := range controls(u, "model/pick/planner/") {
		spec := strings.TrimPrefix(key, "model/pick/planner/")
		if spec != "" && spec != kept {
			pick = key
			break
		}
	}
	if pick == "" {
		t.Fatalf("CR-067-11: no item other than the kept %q is laid out: %v", kept, controls(u, "model/pick/planner/"))
	}

	u.clicks.of(pick).Click()
	draw(u)

	if u.here().modelsNote.Load() == nil {
		t.Error("CR-067-11: a failed save left no reason in the panel's failure note")
	}
	if u.here().carriedWith.Load() != nil {
		t.Errorf("CR-067-11: a failed save asked the service what the next task is carried with")
	}
	if got := dropdownLoad(t).Roles.Planner; got != kept {
		t.Errorf("CR-067-11: models.json holds planner %q after the failed save, want %q", got, kept)
	}
}

// askedAgain says whether the window, having been told nothing since its
// choice was forgotten, asks the service again what a run is carried with —
// waited for, since it asks beside the window.
func askedAgain(u *UI) bool {
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if u.here().carriedWith.Load() != nil {
			return true
		}
	}
	return false
}
