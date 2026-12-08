package gate

import (
	"context"
	"strings"
	"testing"

	"github.com/igannytskyi/iflow/internal/estate"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/testrun"
)

// A claim to repeat set against what its evidence kept is run once more,
// and agrees with the kept output only where the two say the same.
func TestARepeatAgainstWhatWasKept(t *testing.T) {
	needGo(t)
	_, dir := fixture(t)
	c, err := artifact.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	g := New(estate.NewLocal(), WithHome(t.TempDir()))
	ids, _ := Producers(c)
	if len(ids) == 0 {
		t.Fatal("the fixture claims nothing repeats")
	}
	cmd := ProducerCommand(c, ids[0])
	now := runOnce(context.Background(), c.Root, cmd).raw
	for kept, same := range map[string]bool{now: true, "FAIL\tsomething else\n": false} {
		reps, err := g.RepeatAgainst(context.Background(), c, func(string) (string, bool) { return kept, true })
		if err != nil {
			t.Fatal(err)
		}
		if reps[0].Same != same {
			t.Errorf("kept %q: same %v, want %v", kept, reps[0].Same, same)
		}
	}
}

// The run of every arbiter is the framework's whole suite, as Arbiters
// runs it, wherever its go is.
func TestTheArbitersRunIsKnownByItsCommand(t *testing.T) {
	for _, c := range []struct {
		cmd  []string
		want bool
	}{
		{[]string{"/opt/homebrew/bin/go", "test", "-count=1", "./..."}, true},
		{[]string{"go", "test", "-count=1", "./..."}, true},
		{[]string{"go", "test", "-count=1", "-run", "^(TestA)$", "./..."}, false},
		{[]string{"go", "test", "./internal/method/gate/"}, false},
	} {
		if got := IsArbiterRun(c.cmd); got != c.want {
			t.Errorf("%v is the arbiters' run: %v", c.cmd, got)
		}
	}
}

// Two runs of a test claim are the same where every test ended as it did,
// whatever the runner said around them; one test ending otherwise is said.
func TestARepeatIsJudgedByItsTestsOutcomes(t *testing.T) {
	was := testrun.Report{Results: map[string]testrun.Outcome{"TestA": {Passed: true}, "TestB": {}}}
	same := testrun.Report{Results: map[string]testrun.Outcome{"TestA": {Passed: true, Output: "said otherwise"}, "TestB": {Output: "and this"}}}
	if d := differentOutcomes(was, same); d != "" {
		t.Errorf("the same outcomes were said to differ: %s", d)
	}
	other := testrun.Report{Results: map[string]testrun.Outcome{"TestA": {Passed: true}}}
	if d := differentOutcomes(was, other); d != "TestB failed, then did not run" {
		t.Errorf("a test that did not run again was said: %q", d)
	}
	if d := differentOutcomes(was, testrun.Report{Unbuilt: "undefined: x"}); !strings.Contains(d, "built") {
		t.Errorf("a build that failed the second time was said: %q", d)
	}
}

// Two runs of a test report at different times say the same when every
// test ends as it did, and not when one ends otherwise.
func TestARunnersReportRepeatsByItsOutcomes(t *testing.T) {
	first := `{"Time":"2026-11-30T23:44:28Z","Action":"run","Package":"x","Test":"TestA"}
{"Time":"2026-11-30T23:44:28Z","Action":"pass","Package":"x","Test":"TestA","Elapsed":0.01}
`
	second := `{"Time":"2026-12-01T00:10:02Z","Action":"run","Package":"x","Test":"TestA"}
{"Time":"2026-12-01T00:10:02Z","Action":"pass","Package":"x","Test":"TestA","Elapsed":0.03}
`
	if same, d := sameRun(first, second); !same {
		t.Errorf("two passing runs differ: %s", d)
	}
	failed := `{"Action":"run","Package":"x","Test":"TestA"}
{"Action":"fail","Package":"x","Test":"TestA"}
`
	if same, _ := sameRun(first, failed); same {
		t.Error("a test that passed, then failed, was taken to repeat")
	}
}
