package flow

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/igannytskyi/iflow/internal/estate"
	"github.com/igannytskyi/iflow/internal/method/gate"
)

// A unit's check that fails only on tests that failed before its edits is
// held as passing; one failing anything else, one of the change's own tests,
// or a build, is not — and the check before the edits is run once at most.
func TestWhatFailedBeforeTheUnitIsNotTheUnits(t *testing.T) {
	l, _ := languageOfFile("a.go")
	runs := 0
	pre := &before{
		run: func() (string, bool) {
			runs++
			return "--- FAIL: TestEstate (0.00s)\n    --- FAIL: TestEstate/real.json (0.00s)\n--- FAIL: TestCriterion (0.00s)\nFAIL\n", true
		},
		names: func(out string) []string { return failedTests(l, out) },
	}
	var said []string
	judge := excusing(l, map[string]bool{"TestCriterion": true}, pre, func(s string) { said = append(said, s) })
	for _, c := range []struct {
		out  string
		pass bool
	}{
		{"--- FAIL: TestEstate (0.00s)\n    --- FAIL: TestEstate/real.json (0.00s)\nFAIL\tx\t0.1s\n", true},
		{"--- FAIL: TestEstate (0.00s)\n--- FAIL: TestNew (0.00s)\n", false},
		{"--- FAIL: TestCriterion (0.00s)\n", false},
		{"--- FAIL: TestEstate (0.00s)\n./a.go:3:1: undefined: x\nFAIL\tx [build failed]\n", false},
		{"ok\tx\t0.1s\n", false}, // failed with no test named: what failed is not known
	} {
		if ok, _ := judge(false, c.out); ok != c.pass {
			t.Errorf("held %v, want %v:\n%s", ok, c.pass, c.out)
		}
	}
	if ok, _ := judge(true, ""); !ok {
		t.Error("a check that passed was not held as passing")
	}
	if runs != 1 || len(said) != 1 {
		t.Errorf("the check before the edits ran %d times; said %v", runs, said)
	}
}

// In a run, a code unit's check that fails only on an estate test that
// failed before its edits is held as passing, the check before them run in
// a copy of its own.
func TestAUnitsCheckFailingOnlyAsTheEstateDidPasses(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	if err := os.WriteFile(filepath.Join(repo, "broken_test.go"), []byte("package greet\n\nimport \"testing\"\n\nfunc TestBroken(t *testing.T) { t.Fatal(\"broken before any change\") }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	est := estate.NewLocal()
	var judged []bool
	cfg := Config{Model: stubModel{spec, nil}, Executor: stubExecutor{judged: &judged, files: map[string]string{
		"shout_test.go":     "package greet\n\nimport \"testing\"\n\nfunc TestShout(t *testing.T) {\n\tif Shout(\"a\") != \"HELLO, A\" {\n\t\tt.Fatal()\n\t}\n}\n",
		"greet.go":          "package greet\n\nimport \"strings\"\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n\nfunc Shout(n string) string { return strings.ToUpper(Greet(n)) }\n",
		"declared greet.go": "package greet\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n\nfunc Shout(n string) string { return \"\" }\n",
	}}, Estate: est, Gate: gate.New(est), Person: "a test"}
	var run *Run
	run = New(cfg, repo, "make it possible to shout the greeting", func() {
		if run.View().Question != "" {
			go run.Accept()
		}
	})
	_ = run.Start(context.Background()) // the estate's broken test stops it in assurance: that is not what is judged here
	if len(judged) == 0 || !judged[len(judged)-1] {
		t.Errorf("the code unit's check was held %v", judged)
	}
}
