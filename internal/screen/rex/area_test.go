package rex

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/method/meta"
	"github.com/igannytskyi/iflow/internal/service"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// ansi is the colours and weights a row is written with.
var ansi = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// texts is what the rows say, and opens is what each opens, by what it
// says, its colours left out.
func texts(rs []row) (string, map[string]target) {
	var b strings.Builder
	opens := map[string]target{}
	for _, r := range rs {
		plain := strings.TrimSpace(ansi.ReplaceAllString(r.text, ""))
		b.WriteString(plain + "\n")
		if r.to != (target{}) {
			opens[plain] = r.to
		}
	}
	return b.String(), opens
}

// A plan's area shows its units, each opening its ticket where it has
// one, the plan where not; what it spent is one click from the costs.
func TestAPlansAreaOpensEachUnitsTicket(t *testing.T) {
	t.Parallel()
	dir := change(t)
	plan := meta.Plan{Schema: meta.Version(meta.Plan{}), Name: "shout", Units: []meta.WorkUnit{{ID: "WU-001-01", Class: "C3", Title: "the shout"}, {ID: "WU-001-02", Class: "C3", Title: "its test", DependsOn: []string{"WU-001-01"}}}}
	if err := artifact.Save(dir, artifact.Plan, &plan); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, unitsDir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, unitsDir, "WU-001-01.md"), []byte("# WU-001-01\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st := service.State{}
	st.Areas[2] = protocol.Done
	v := areaOf(2, dir, st, true, protocol.ChangeDoc{Costs: []protocol.Cost{{Area: 2, CostUSD: 0.5}, {Area: 1, CostUSD: 0.25}}})
	text, opens := texts(v.rows(120))
	if got := opens["WU-001-01 the shout"]; got.doc != filepath.Join(unitsDir, "WU-001-01.md") {
		t.Errorf("the first unit opens %+v in\n%s", got, text)
	}
	if got := opens["WU-001-02 its test after WU-001-01"]; got.doc != documents[2].file {
		t.Errorf("the second unit opens %+v in\n%s", got, text)
	}
	if got := opens["✓ 2 plan   ▸ $0.500 here, $0.750 in all"]; !got.costs {
		t.Errorf("the costs are not opened from\n%s", text)
	}
	if v.standing().state != "clear" {
		t.Errorf("the area done stands %+v", v.standing())
	}
}

// An area that waits for the person says what it asks and offers to
// accept or send it back; one the task stopped in says why, and offers to
// carry it on or mend it; a unit at work opens its agent's pane.
func TestAnAreaOffersWhatThePersonCanDoThere(t *testing.T) {
	t.Parallel()
	dir := change(t)
	plan := meta.Plan{Schema: meta.Version(meta.Plan{}), Name: "shout", Units: []meta.WorkUnit{{ID: "WU-001-01", Class: "C3", Title: "the shout"}}}
	if err := artifact.Save(dir, artifact.Plan, &plan); err != nil {
		t.Fatal(err)
	}
	st := service.State{RunDelta: protocol.RunDelta{Question: "Accept the plan?"}}
	st.Areas[4] = protocol.Waiting
	_, opens := texts(areaOf(4, dir, st, true, protocol.ChangeDoc{}).rows(120))
	if opens["▸ accept"].act != "accept" || opens["▸ send it back, saying why"].act != "refuse" {
		t.Errorf("waiting, it offers %v", opens)
	}
	if opens["WU-001-01 not begun  the shout"].pane != "WU-001-01" {
		t.Errorf("the unit opens %v", opens)
	}
	doc := protocol.ChangeDoc{Change: protocol.Change{Reached: 3, Stopped: 4}, Record: []protocol.Crossing{{Stage: "stopped", Note: "the model failed"}}}
	v := areaOf(4, dir, service.State{}, false, doc)
	text, opens := texts(v.rows(120))
	var acts []string
	for _, to := range opens {
		if to.act != "" {
			acts = append(acts, to.act)
		}
	}
	slices.Sort(acts)
	if !strings.Contains(text, "the model failed") || !slices.Equal(acts, []string{"fix", "respec", "resume"}) || v.standing().state != "blocked" {
		t.Errorf("stopped, it offers %v in\n%s", acts, text)
	}
}

// An area's tab is labelled with its number and its name, and marked
// once the area is passed; the label names the area back.
func TestAnAreasTabIsMarkedOnceItIsPassed(t *testing.T) {
	t.Parallel()
	if TabOf(4, false) != "4 execute" || TabOf(4, true) != "4 execute ✓" || areaOfTab("4 execute ✓") != 4 || areaOfTab("git") != 0 {
		t.Error("the tabs are not labelled by their areas")
	}
}
