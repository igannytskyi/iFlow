package gate

import "testing"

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
