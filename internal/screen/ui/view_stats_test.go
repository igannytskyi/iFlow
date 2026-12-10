package ui

import (
	"strings"
	"testing"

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
