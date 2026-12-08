package flow

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/igannytskyi/iflow/internal/agent/harness"
	"github.com/igannytskyi/iflow/internal/language"
	"github.com/igannytskyi/iflow/internal/testrun"
)

// realCase is what a real run left, kept to be judged again: the commit of
// the framework it ran on, the candidates laid over it in order, the tests
// run, and how the framework must read their run.
type realCase struct {
	About  string   `json:"about"`
	Commit string   `json:"commit"`
	Layers []string `json:"layers"`
	Tests  []string `json:"tests"`
	Failed []string `json:"failed"`
	NotRun []string `json:"not_run"`
	// OS is the one system the case is read on, where it is bound to one:
	// a case of the window's tests is the Mac's, as the window is — the
	// server's build, on Linux, has none.
	OS string `json:"os,omitempty"`
}

// What real runs left — a real contract, real tests, on the framework's own
// repository as it stood — is judged again by the framework as it stands:
// free, and with what a real run does, not what a stub imagines.
func TestRealRunsAreReadAsTheyHappened(t *testing.T) {
	t.Parallel()
	cases, _ := filepath.Glob(filepath.Join("testdata", "realruns", "*", "case.json"))
	if len(cases) == 0 {
		t.Fatal("no real run is kept")
	}
	top, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		t.Skip("not in the framework's repository")
	}
	root := strings.TrimSpace(string(top))
	for _, file := range cases {
		dir := filepath.Dir(file)
		t.Run(filepath.Base(dir), func(t *testing.T) {
			b, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			var c realCase
			if err := json.Unmarshal(b, &c); err != nil {
				t.Fatal(err)
			}
			if c.OS != "" && c.OS != runtime.GOOS {
				t.Skipf("the case is read on %s alone", c.OS)
			}
			// A copy of the repository may hold less history than the
			// framework's own, as the bench's copies of an estate do: then the
			// framework as it stood at the case is not here to be read.
			if err := exec.Command("git", "-C", root, "cat-file", "-e", c.Commit+"^{commit}").Run(); err != nil {
				t.Skipf("the framework at %s is not in this copy's history", c.Commit)
			}
			estate := t.TempDir()
			tarball := filepath.Join(t.TempDir(), "framework.tar")
			if out, err := exec.Command("git", "-C", root, "archive", "--format=tar", "-o", tarball, c.Commit).CombinedOutput(); err != nil {
				t.Fatalf("the framework at %s could not be archived: %s", c.Commit, out)
			}
			if out, err := exec.Command("tar", "-x", "-f", tarball, "-C", estate).CombinedOutput(); err != nil {
				t.Fatalf("the framework at %s could not be unpacked: %s", c.Commit, out)
			}
			var layers []string
			for _, l := range c.Layers {
				abs, _ := filepath.Abs(filepath.Join(dir, l))
				layers = append(layers, abs)
			}
			ws, err := harness.Snapshot(estate, layers...)
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(ws)
			prof, ok := detect(ws)
			if !ok {
				t.Fatal("the estate's tests cannot be run")
			}
			run := runTests(context.Background(), ws, prof, c.Tests)
			if !run.Reported {
				t.Fatalf("the run was not read from its report: %s", run.Why)
			}
			failed, notRun := run.failed(c.Tests), run.notRun(c.Tests)
			slices.Sort(failed)
			slices.Sort(notRun)
			want := slices.Sorted(slices.Values(c.Failed))
			if !slices.Equal(failed, want) || !slices.Equal(notRun, c.NotRun) && len(notRun)+len(c.NotRun) > 0 {
				t.Errorf("%s\nfailed %v, want %v\nnot run %v, want %v\n%s", c.About, failed, want, notRun, c.NotRun, lastLines(run.Out, 20))
			}
		})
	}
}

// A Go run is read from go test's own report: a test that passes, one that
// fails, one whose goroutine panics, and one not found, each by its name.
func TestAGoRunIsReadFromItsReport(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for f, body := range map[string]string{
		"go.mod": "module example.com/greet\n\ngo 1.22\n",
		"greet_test.go": `package greet

import "testing"

func TestPasses(t *testing.T) {}

func TestFails(t *testing.T) { t.Fatal("wrong greeting") }

func TestSub(t *testing.T) {
	t.Parallel()
	t.Run("inner", func(t *testing.T) {})
}

func TestPanicsFirst(t *testing.T) { panic("not yet: Shout") }

func TestReachedAfterAPanic(t *testing.T) {}

func TestPanicsInAGoroutine(t *testing.T) {
	t.Parallel()
	go func() { panic("boom") }()
	select {} // the panic ends the binary
}
`,
	} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	prof := profile{Language: goLanguage(t)}
	names := []string{"TestPanicsFirst", "TestPasses", "TestFails", "TestSub", "TestReachedAfterAPanic", "TestPanicsInAGoroutine", "TestNowhere"}
	run := runTests(context.Background(), dir, prof, names)
	if !run.Reported {
		t.Fatalf("the run was not read from its report: %s\n%s", run.Why, run.Out)
	}
	// A panic ends the binary; the tests after it are run again, not taken
	// to be missing.
	if got := run.passing(names); !slices.Equal(got, []string{"TestPasses", "TestSub", "TestReachedAfterAPanic"}) {
		t.Errorf("passing %q", got)
	}
	failed := run.failed(names)
	if !slices.Contains(failed, "TestFails") || !slices.Contains(failed, "TestNowhere") || slices.Contains(failed, "TestPasses") {
		t.Errorf("failed %q", failed)
	}
	// A goroutine's panic ends the binary: the test running then, and every
	// test not reached, did not pass — none is taken to have.
	if slices.Contains(run.passing(names), "TestPanicsInAGoroutine") {
		t.Error("the test whose goroutine panicked was taken to pass")
	}
	if !slices.Contains(failed, "TestPanicsFirst") {
		t.Errorf("the test that panicked is not failed: %q", failed)
	}
	if got := run.notRun(names); !slices.Equal(got, []string{"TestNowhere"}) {
		t.Errorf("not run %q", got)
	}
	if o := run.Results["TestFails"]; o.Passed || !contains(o.Output, "wrong greeting") {
		t.Errorf("what the failing test said was not kept: %+v", o)
	}

	// Tests that do not build did not run: the report says the build's
	// words, and no test is taken to be missing.
	if err := os.WriteFile(filepath.Join(dir, "greet_test.go"), []byte("package greet\n\nimport \"testing\"\n\nfunc TestPasses(t *testing.T) { undefinedThing() }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run = runTests(context.Background(), dir, prof, []string{"TestPasses"})
	if !run.Reported || !contains(run.Unbuilt, "undefined: undefinedThing") || len(run.notRun([]string{"TestPasses"})) > 0 || len(run.failed([]string{"TestPasses"})) != 1 {
		t.Errorf("a build that failed was not read as such: %+v", run)
	}
}

// A JUnit report — pytest's, node's nested suites — is read case by case,
// a case's parameters taken off its name.
func TestAJUnitReportIsReadCaseByCase(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "report.xml")
	xml := `<?xml version="1.0"?>
<testsuites>
  <testsuite name="pytest">
    <testcase classname="tests.test_greet" name="test_greets"/>
    <testcase classname="tests.test_greet" name="test_shouts[1]"/>
    <testcase classname="tests.test_greet" name="test_shouts[2]"><failure message="assert">AssertionError: HELLO</failure></testcase>
    <testcase classname="tests.test_greet" name="test_later"><skipped message="not yet"/></testcase>
  </testsuite>
  <testsuite name="node">
    <testsuite name="greeting">
      <testcase name="greet names the person"/>
      <testcase name="says goodbye"><error message="TypeError">boom</error></testcase>
    </testsuite>
  </testsuite>
</testsuites>`
	if err := os.WriteFile(file, []byte(xml), 0o644); err != nil {
		t.Fatal(err)
	}
	rep, err := testrun.ReadJUnit(nil, file, "")
	if err != nil {
		t.Fatal(err)
	}
	res := rep.Results
	run := testRun{Reported: true, Results: res}
	names := []string{"test_greets", "test_shouts", "test_later", "greet names the person", "says goodbye"}
	if got := run.failed(names); !slices.Equal(got, []string{"test_shouts", "says goodbye"}) {
		t.Errorf("failed %q", got)
	}
	if !res["test_later"].Skipped || !contains(res["test_shouts"].Output, "AssertionError") {
		t.Errorf("read %+v", res)
	}
	if _, err := testrun.ReadJUnit(nil, filepath.Join(t.TempDir(), "none.xml"), t.TempDir()); err == nil {
		t.Error("a report that was not written was read")
	}
}

func contains(s, sub string) bool { return strings.Contains(s, sub) }

// goLanguage is Go, as the framework knows it.
func goLanguage(t *testing.T) language.Language {
	t.Helper()
	l, ok := language.OfFile("a.go")
	if !ok {
		t.Fatal("Go is not known")
	}
	return l
}
