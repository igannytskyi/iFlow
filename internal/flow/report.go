package flow

import (
	"context"
	"os"
	"slices"
	"time"

	"github.com/igannytskyi/iflow/internal/testrun"
)

// A test run is read from the report its runner writes for machines, never
// from what it writes for people: which tests ran, which passed, which
// failed, each by its name. A panic, a timeout, a failure in a goroutine,
// a path as the copy holds it — what a pattern over the runner's prose
// misses — the report states as the outcome of a named test.

// testRun is a run of tests: whether the run as a whole passed, what it
// said for people, and, where its runner reports for machines, how each
// test ended.
type testRun struct {
	Passed   bool
	Out      string
	Took     time.Duration
	Reported bool                       // the runner reported each test
	Results  map[string]testrun.Outcome // by test name, where Reported
	Unbuilt  string                     // what the build said, where the tests did not build and so did not run
	Cmd      []string                   // the command run, as it was run, where the runner reported
	Raw      string                     // what it wrote, its report among it, where the runner reported
	Why      string                     // why there is no report, where there is none
}

// report is how a language's runner is asked for a report of the tests
// named, and how the report is read: the command, given the file it may
// write the report to, and the reader, given what the command wrote and
// the copy it ran in.
type report struct {
	cmd func(names []string, file, dir string) []string
	// all is the command for every test of the packages the paths are in,
	// or of the whole suite where it cannot tell them apart.
	all  func(paths []string, file, dir string) []string
	read func(out []byte, file, dir string) (testrun.Report, error)
	// again, where given, readies the runs after the first in dir: what
	// was built for them is built once and run as often as they are, not
	// built again for each. It answers the command for the tests named and
	// the folder it runs in, and what removes what it built; false where
	// it cannot, and each run is then built as the first was.
	again func(ctx context.Context, dir string, names []string) (cmd func(names []string) (string, []string), done func(), ok bool)
}

// runTests runs the tests named in dir as the estate's profile runs them,
// and reads how each ended from its runner's report where it writes one.
func runTests(ctx context.Context, dir string, prof profile, names []string) testRun {
	var cleanups []func()
	defer func() {
		for _, c := range cleanups {
			c()
		}
	}()
	run := runOnce(ctx, dir, prof, names)
	rerun := func(names []string) testRun { return runOnce(ctx, dir, prof, names) }
	readied := false
	ready := func(left []string) {
		if readied || prof.report == nil || prof.report.again == nil {
			return
		}
		readied = true
		cmd, done, ok := prof.report.again(ctx, dir, left)
		if !ok {
			return
		}
		cleanups = append(cleanups, done)
		rerun = func(names []string) testRun {
			at, c := cmd(names)
			return runReported(ctx, at, dir, prof, c, "")
		}
	}
	// A test that panics ends the run where it stands: the tests not
	// reached were not run, not missing. They are run again, without the
	// ones that ended, until each has an outcome or a run reaches none.
	for run.Reported && run.Unbuilt == "" {
		left := run.notRun(names)
		if len(left) == 0 || len(left) == len(names) && len(run.Results) == 0 {
			break
		}
		ready(left)
		more := rerun(left)
		if !more.Reported || len(more.Results) == 0 {
			// The run ended reaching none of them: a goroutine's panic, which
			// no test is named for. Each is run alone; one whose run fails is
			// the one that failed, one whose run passes was found nowhere.
			for _, n := range left {
				one := rerun([]string{n})
				switch {
				case len(one.Results) > 0:
					for k, o := range one.Results {
						run.Results[k] = o
					}
				case !one.Passed:
					run.Results[n] = testrun.Outcome{Output: one.Out}
				}
				run.Took += one.Took
			}
			break
		}
		for n, o := range more.Results {
			run.Results[n] = o
		}
		run.Out += more.Out
		run.Took += more.Took
		run.Passed = run.Passed && more.Passed
	}
	return run
}

// runOnce is one run of the tests named.
func runOnce(ctx context.Context, dir string, prof profile, names []string) testRun {
	if prof.report == nil {
		ok, out, took := runIn(ctx, dir, resolve(dir, prof.only(names)))
		return testRun{Passed: ok, Out: out, Took: took, Why: prof.name + " writes no report this framework reads; the run is judged as a whole"}
	}
	f, err := os.CreateTemp("", "iflow-report-*")
	if err != nil {
		ok, out, took := runIn(ctx, dir, resolve(dir, prof.only(names)))
		return testRun{Passed: ok, Out: out, Took: took, Why: "no file for the report: " + err.Error()}
	}
	file := f.Name()
	_ = f.Close()
	defer os.Remove(file)
	cmd := prof.report.cmd(names, file, dir) // as a claim names it: run wherever its tool is
	return runReported(ctx, dir, dir, prof, cmd, file)
}

// runReported runs cmd in at, a folder of the copy dir, and reads the
// report it writes: to file, where it writes one there; "" where it is
// what it says.
func runReported(ctx context.Context, at, dir string, prof profile, cmd []string, file string) testRun {
	ok, out, took := runIn(ctx, at, resolve(at, cmd))
	rep, err := prof.report.read([]byte(out), file, dir)
	if err != nil {
		return testRun{Passed: ok, Out: out, Took: took, Why: "its report could not be read: " + err.Error()}
	}
	text := out
	if prof.name == "go test" {
		text = testrun.GoText([]byte(out)) // what go test says for people, out of its report
	}
	return testRun{Passed: ok, Out: text, Took: took, Reported: true, Results: rep.Results, Unbuilt: rep.Unbuilt, Cmd: cmd, Raw: out}
}

// runAll runs every test of the packages paths are in, in dir, and reads
// how each ended; a run not reported where the runner writes no report.
func runAll(ctx context.Context, dir string, prof profile, paths []string) testRun {
	if prof.report == nil || prof.report.all == nil {
		return testRun{Why: prof.name + " writes no report of every test this framework reads"}
	}
	f, err := os.CreateTemp("", "iflow-report-*")
	if err != nil {
		return testRun{Why: "no file for the report: " + err.Error()}
	}
	file := f.Name()
	_ = f.Close()
	defer os.Remove(file)
	return runReported(ctx, dir, dir, prof, prof.report.all(paths, file, dir), file)
}

// failing is every test the report says did not pass.
func (t testRun) failing() []string {
	var out []string
	for n, o := range t.Results {
		if !o.Passed && !o.Skipped {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out
}

// failed is those of names that did not pass: failed, or not run at all.
// Where the run was not reported test by test, it is every name, if the
// run failed.
func (t testRun) failed(names []string) []string {
	if !t.Reported {
		if t.Passed {
			return nil
		}
		return slices.Clone(names)
	}
	var out []string
	for _, n := range names {
		if o, ok := t.Results[n]; !ok || (!o.Passed && !o.Skipped) {
			out = append(out, n)
		}
	}
	return out
}

// notRun is those of names the report says nothing of: tests the runner
// did not find where they were written.
func (t testRun) notRun(names []string) []string {
	if !t.Reported || t.Unbuilt != "" {
		return nil // not run because they did not build: that is said by Unbuilt
	}
	var out []string
	for _, n := range names {
		if _, ok := t.Results[n]; !ok {
			out = append(out, n)
		}
	}
	return out
}

// passing is those of names that passed.
func (t testRun) passing(names []string) []string {
	if !t.Reported {
		if t.Passed {
			return slices.Clone(names)
		}
		return nil
	}
	var out []string
	for _, n := range names {
		if o := t.Results[n]; o.Passed {
			out = append(out, n)
		}
	}
	return out
}
