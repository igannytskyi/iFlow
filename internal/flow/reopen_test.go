package flow

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/igannytskyi/iflow/internal/estate"
	"github.com/igannytskyi/iflow/internal/github"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/method/gate"
	"github.com/igannytskyi/iflow/internal/method/meta"
	"github.com/igannytskyi/iflow/internal/tuning"
)

// A change whose landing stopped on another change's edits of the same
// lines is not landed again as it was when resumed: that would only stop
// again. Its units are executed again, on the estate as it is now.
func TestAChangeTheEstateMovedOverIsExecutedAgainWhenResumed(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	est := estate.NewLocal()
	other := "package greet\n\n// changed by another change\nfunc Greet(n string) string { return \"Hi, \" + n }\n"
	cfg := Config{
		Model: stubModel{answer: spec},
		Executor: stubExecutor{files: map[string]string{
			"shout_test.go": "package greet\n\nimport \"testing\"\n\nfunc TestShout(t *testing.T) {\n\tif Shout(\"a\") != \"HELLO, A\" {\n\t\tt.Fatal()\n\t}\n}\n",
			"greet.go":      "package greet\n\nimport \"strings\"\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n\nfunc Shout(n string) string { return strings.ToUpper(Greet(n)) }\n",
		}, meanwhile: func() { _ = os.WriteFile(filepath.Join(repo, "greet.go"), []byte(other), 0o644) }},
		Estate: est, Gate: gate.New(est), Person: "a test",
	}
	accept := func(run **Run) func() {
		return func() {
			if v := (*run).View(); v.Question != "" {
				go (*run).Accept()
			}
		}
	}
	var first *Run
	first = New(cfg, repo, "make it possible to shout the greeting", accept(&first))
	if err := first.Start(context.Background()); err == nil {
		t.Fatal("the change landed on ground that moved under it")
	}
	var run *Run
	run, err := Resume(cfg, repo, first.View().Dir, accept(&run))
	if err != nil {
		t.Fatal(err)
	}
	if run.from != 3 || !strings.Contains(run.redo, "greet.go") {
		t.Fatalf("resumed from %d, redo %q", run.from, run.redo)
	}
	if err := run.Start(context.Background()); err != nil {
		for _, s := range run.View().Steps {
			t.Logf("%d %s", s.Area, s.Text)
		}
		t.Fatalf("executed again on the estate as it is now, it did not land: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(repo, "greet.go")); !strings.Contains(string(b), "Shout") {
		t.Errorf("greet.go:\n%s", b)
	}
}

// A change is carried again in its own folder, from its plan or from its
// specification: what it wrote from there on is kept under superseded/, the
// record says it was reopened, and it lands again passing the gate.
func TestAReopenedChangeIsCarriedAgain(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	est := estate.NewLocal()
	files := map[string]string{
		"shout_test.go": "package greet\n\nimport \"testing\"\n\nfunc TestShout(t *testing.T) {\n\tif Shout(\"a\") != \"HELLO, A\" {\n\t\tt.Fatal()\n\t}\n}\n",
		"greet.go":      "package greet\n\nimport \"strings\"\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n\nfunc Shout(n string) string { return strings.ToUpper(Greet(n)) }\n",
	}
	var prompts []string
	cfg := Config{Model: stubModel{spec, &prompts}, Executor: stubExecutor{files: files}, Estate: est, Gate: gate.New(est), Person: "a test"}
	carry := func(run *Run) {
		t.Helper()
		run.changed = func() {
			if v := run.View(); v.Question != "" {
				go run.Accept()
			}
		}
		if err := run.Start(context.Background()); err != nil {
			for _, s := range run.View().Steps {
				t.Logf("%d %s", s.Area, s.Text)
			}
			t.Fatalf("the change did not land: %v", err)
		}
	}
	first := New(cfg, repo, "make it possible to shout the greeting", nil)
	carry(first)
	dir := first.View().Dir
	for i, from := range []int{2, 1} {
		// What the person asks for is new behaviour: tests that fail on the
		// estate as the first landing left it, and code that passes them.
		bang := strings.Repeat("!", i+1)
		files["shout_test.go"] = "package greet\n\nimport \"testing\"\n\nfunc TestShout(t *testing.T) {\n\tif Shout(\"a\") != \"HELLO, A" + bang + "\" {\n\t\tt.Fatal()\n\t}\n}\n"
		files["greet.go"] = "package greet\n\nimport \"strings\"\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n\nfunc Shout(n string) string { return strings.ToUpper(Greet(n)) + \"" + bang + "\" }\n"
		prompts = nil
		again := cfg
		again.Planner = planned{stubModel{spec, &prompts}, plan}
		run, err := Reopen(again, repo, dir, from, "shout with an exclamation mark", nil)
		if err != nil {
			t.Fatal(err)
		}
		carry(run)
		if run.View().Dir != dir {
			t.Errorf("reopened into %s, not its own folder", run.View().Dir)
		}
		handed := strings.Join(prompts, "\n")
		if !strings.Contains(handed, "shout with an exclamation mark") {
			t.Errorf("from %d: the person's words were not handed on", from)
		}
		c, err := artifact.Load(dir)
		if err != nil {
			t.Fatal(err)
		}
		if rep := cfg.Gate.Check(context.Background(), c); !rep.Passed() {
			t.Errorf("from %d: the change does not pass the gate again: %v", from, rep.Problems())
		}
		reopened := 0
		for _, cr := range c.Meta.Record {
			if cr.Stage == "reopened" {
				reopened++
			}
		}
		if reopened == 0 || c.Meta.Intent.ID != "INT-001" {
			t.Errorf("from %d: the record does not say it was reopened, or the number moved: %d, %s", from, reopened, c.Meta.Intent.ID)
		}
	}
	for _, kept := range []string{"superseded/1/02-plan.json", "superseded/2/01-specification.json", "superseded/2/change.md"} {
		if _, err := os.Stat(filepath.Join(dir, kept)); err != nil {
			t.Errorf("%s was not kept", kept)
		}
	}
	if _, err := Reopen(cfg, repo, dir, 3, "x", nil); err == nil {
		t.Error("reopened from area 3")
	}
}

// A change that stopped is carried on from where it stopped, in its own
// folder, without doing again what it finished, and lands passing the gate.
func TestAStoppedChangeIsResumed(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"shout_test.go": "package greet\n\nimport \"testing\"\n\nfunc TestShout(t *testing.T) {\n\tif Shout(\"a\") != \"HELLO, A\" {\n\t\tt.Fatal()\n\t}\n}\n",
		"greet.go":      "package greet\n\nimport \"strings\"\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n\nfunc Shout(n string) string { return strings.ToUpper(Greet(n)) }\n",
	}
	land := func(t *testing.T, cfg Config, run *Run) {
		t.Helper()
		run.changed = func() {
			if v := run.View(); v.Question != "" {
				go run.Accept()
			}
		}
		if err := run.Start(context.Background()); err != nil {
			for _, s := range run.View().Steps {
				t.Logf("%d %s", s.Area, s.Text)
			}
			t.Fatalf("it did not land: %v", err)
		}
		c, err := artifact.Load(run.View().Dir)
		if err != nil {
			t.Fatal(err)
		}
		if rep := cfg.Gate.Check(context.Background(), c); !rep.Passed() {
			t.Errorf("it does not pass the gate: %v", rep.Problems())
		}
		if !slices.ContainsFunc(c.Meta.Record, func(e meta.Crossing) bool { return strings.HasPrefix(e.Note, acceptedNote) }) {
			t.Error("the record does not say the criteria were accepted")
		}
	}
	t.Run("at the specification", func(t *testing.T) {
		t.Parallel()
		repo := estateFixture(t)
		est := estate.NewLocal()
		var prompts []string
		cfg := Config{Model: stubModel{spec, &prompts}, Executor: stubExecutor{files: files}, Estate: est, Gate: gate.New(est), Person: "a test"}
		ctx, stop := context.WithCancel(context.Background())
		var first *Run
		first = New(cfg, repo, "make it possible to shout the greeting", func() {
			if first.View().Question != "" {
				stop() // the person never answers: the window is closed
			}
		})
		if err := first.Start(ctx); err == nil {
			t.Fatal("the run did not stop")
		}
		written := len(prompts)
		run, err := Resume(cfg, repo, first.View().Dir, nil)
		if err != nil {
			t.Fatal(err)
		}
		if run.from != 1 || !run.resumed {
			t.Fatalf("resumed from %d", run.from)
		}
		land(t, cfg, run)
		for _, p := range prompts[written:] {
			if strings.HasPrefix(p, "The task, as a person wrote it") {
				t.Error("the specification was written again")
			}
		}
	})
	t.Run("after the criteria were accepted", func(t *testing.T) {
		t.Parallel()
		repo := estateFixture(t)
		est := estate.NewLocal()
		var prompts []string
		cfg := Config{Model: stubModel{spec, &prompts}, Executor: stubExecutor{files: files}, Estate: est, Gate: gate.New(est), Person: "a test"}
		ctx, stop := context.WithCancel(context.Background())
		var first *Run
		first = New(cfg, repo, "make it possible to shout the greeting", func() {
			if first.View().Question != "" {
				stop()
			}
		})
		if err := first.Start(ctx); err == nil {
			t.Fatal("the run did not stop")
		}
		// Accepted, and stopped before the plan was kept.
		if err := first.record("specification", first.id("SPEC"), acceptedNote+"a test"); err != nil {
			t.Fatal(err)
		}
		run, err := Resume(cfg, repo, first.View().Dir, nil)
		if err != nil {
			t.Fatal(err)
		}
		if run.from != 2 || run.resumed {
			t.Fatalf("resumed from %d, the specification put to the person again: %v", run.from, run.resumed)
		}
		var asked []string
		var mu sync.Mutex
		run.changed = func() {
			if v := run.View(); v.Question != "" {
				mu.Lock()
				asked = append(asked, v.Question)
				mu.Unlock()
				go run.Accept()
			}
		}
		if err := run.Start(context.Background()); err != nil {
			t.Fatalf("it did not land: %v", err)
		}
		mu.Lock()
		defer mu.Unlock()
		for _, q := range asked {
			if strings.HasPrefix(q, "Is this the change you want") {
				t.Errorf("the criteria accepted were put to the person again: %q", q)
			}
		}
	})
	t.Run("stopped by request", func(t *testing.T) {
		t.Parallel()
		repo := estateFixture(t)
		est := estate.NewLocal()
		cfg := Config{Model: stubModel{answer: spec}, Executor: stubExecutor{files: files}, Estate: est, Gate: gate.New(est), Person: "a test"}
		var first *Run
		var asked sync.Once // what changed is said from every goroutine the run works in
		first = New(cfg, repo, "make it possible to shout the greeting", func() {
			if v := first.View(); v.Question != "" {
				asked.Do(func() {
					go func() {
						if err := Stop(v.Dir, "someone in another window"); err != nil {
							t.Error(err)
						}
					}()
				})
			}
		})
		if err := first.Start(context.Background()); err == nil {
			t.Fatal("the run did not stop when asked")
		}
		c, err := artifact.Load(first.View().Dir)
		if err != nil {
			t.Fatal(err)
		}
		if last := c.Meta.Record[len(c.Meta.Record)-1]; last.Stage != "stopped" || !strings.Contains(last.Note, "someone in another window") {
			t.Errorf("the record does not say who stopped it: %+v", last)
		}
		run, err := Resume(cfg, repo, first.View().Dir, nil)
		if err != nil {
			t.Fatal(err)
		}
		land(t, cfg, run)
	})
	t.Run("in execution", func(t *testing.T) {
		t.Parallel()
		repo := estateFixture(t)
		est := estate.NewLocal()
		fail := true
		cfg := Config{Model: stubModel{answer: spec}, Executor: failing{stubExecutor{files: files}, &fail}, Estate: est, Gate: gate.New(est), Person: "a test"}
		first := New(cfg, repo, "make it possible to shout the greeting", nil)
		first.changed = func() {
			if first.View().Question != "" {
				go first.Accept()
			}
		}
		if err := first.Start(context.Background()); err == nil {
			t.Fatal("the run did not stop")
		}
		if c, _ := artifact.Load(first.View().Dir); c.Meta.Record[len(c.Meta.Record)-1].Stage != "stopped" {
			t.Errorf("the record does not say the run stopped: %+v", c.Meta.Record[len(c.Meta.Record)-1])
		}
		run, err := Resume(cfg, repo, first.View().Dir, nil)
		if err != nil {
			t.Fatal(err)
		}
		if run.from != 3 {
			t.Fatalf("resumed from %d", run.from)
		}
		land(t, cfg, run)
	})
	t.Run("after execution", func(t *testing.T) {
		t.Parallel()
		repo := estateFixture(t)
		est := estate.NewLocal()
		cfg := Config{Model: stubModel{answer: spec}, Executor: stubExecutor{files: files}, Estate: est, Gate: gate.New(est), Person: "a test"}
		first := New(cfg, repo, "make it possible to shout the greeting", nil)
		land(t, cfg, first)
		dir := first.View().Dir
		// Every file the change may write had its prior state kept, the
		// tests it wrote among them: one it made had none.
		if _, existed, known := artifact.Prior(dir, "shout_test.go"); !known || existed {
			t.Errorf("the test file the change made: known %v, existed %v", known, existed)
		}
		if _, existed, known := artifact.Prior(dir, "greet_test.go"); !known || !existed {
			t.Errorf("the suite's test file: known %v, existed %v", known, existed)
		}
		// As if it had stopped before it was judged: the code back as it
		// was, no assurance, no landing.
		for _, name := range []string{"05-assurance.json", "05-assurance.md", "06-landing.json", "06-landing.md"} {
			os.Remove(filepath.Join(dir, name))
		}
		b, _ := os.ReadFile(filepath.Join(dir, "baseline", "greet.go.before"))
		os.WriteFile(filepath.Join(repo, "greet.go"), b, 0o644)
		os.Remove(filepath.Join(repo, "shout_test.go"))
		run, err := Resume(cfg, repo, dir, nil)
		if err != nil {
			t.Fatal(err)
		}
		if run.from != 5 {
			t.Fatalf("resumed from %d", run.from)
		}
		land(t, cfg, run)
		if b, _ := os.ReadFile(filepath.Join(repo, "greet.go")); !strings.Contains(string(b), "Shout") {
			t.Error("the candidate did not land")
		}
	})
}

// A specification written before the model said which tests are written
// first says it through its arbiters: those it keeps out of its scope that
// the estate does not hold yet.
func TestTheTestsWrittenFirstAreInferred(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	s := &meta.Specification{Name: "x", Scope: meta.Scope{Included: []string{"greet.go"}, Excluded: []string{"shout_test.go", "greet_test.go"}},
		Criteria: []meta.Criterion{{ID: "CR-001-01"}, {ID: "CR-001-02"}},
		Arbiters: []meta.Arbiter{{Path: "shout_test.go", Arbitrates: "CR-001-01"}, {Path: "greet_test.go", Arbitrates: "CR-001-02"}}}
	d := draftOf(&meta.Intent{Statement: "s"}, s, repo)
	if !slices.Equal(d.NewTests, []string{"shout_test.go"}) || !slices.Equal(d.SuiteTests, []string{"greet_test.go"}) || !d.Criteria[0].New || d.Criteria[1].New {
		t.Errorf("inferred %v, %v, %+v", d.NewTests, d.SuiteTests, d.Criteria)
	}
}

// A change stopped because the person did not affirm it, resumed and
// refused again, is carried again from admission all the same.
func TestARefusedChangeResumedIsMended(t *testing.T) {
	t.Parallel()
	human := strings.Replace(spec, `{"criterion":"Nothing else in the estate moves."`, `{"criterion":"The greeting reads well","when":"a person reads a shouted greeting","then":"it reads as a greeting, not as an error","plan":"not-required","threshold":"the person's word","judged_by_new_tests":false,"procedure":"human"},
 {"criterion":"Nothing else in the estate moves."`, 1)
	files := map[string]string{
		"shout_test.go": "package greet\n\nimport \"testing\"\n\nfunc TestShout(t *testing.T) {\n\tif Shout(\"a\") != \"HELLO, A\" {\n\t\tt.Fatal()\n\t}\n}\n",
		"greet.go":      "package greet\n\nimport \"strings\"\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n\nfunc Shout(n string) string { return strings.ToUpper(Greet(n)) }\n",
	}
	repo := estateFixture(t)
	est := estate.NewLocal()
	cfg := Config{Model: planned{stubModel{answer: human}, humanPlan}, Executor: stubExecutor{files: files}, Estate: est, Gate: gate.New(est), Person: "a test"}
	answer := func(run **Run, refuse *int) func() {
		return func() {
			v := (*run).View()
			if v.Question == "" {
				return
			}
			if v.Areas[5] == Waiting && *refuse > 0 {
				*refuse--
				go (*run).Refuse("it reads like an error", nil)
				return
			}
			go (*run).Accept()
		}
	}
	var first *Run
	refuse := 1 + tuning.Default().Flow.Refusals
	first = New(cfg, repo, "make it possible to shout the greeting", answer(&first, &refuse))
	if err := first.Start(context.Background()); err == nil {
		t.Fatal("a change never affirmed landed")
	}
	var run *Run
	refuse = 1
	run, err := Resume(cfg, repo, first.View().Dir, answer(&run, &refuse))
	if err != nil {
		t.Fatal(err)
	}
	if err := run.Start(context.Background()); err != nil {
		t.Fatalf("refused once on resuming, then affirmed, it did not land: %v", err)
	}
}

// A run stopped while it carried a change again with what the person said
// is resumed with it; once the change is admitted again, it is spent.
func TestAMendStoppedIsResumedWithThePersonsWords(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	add := func(stage, note string) {
		if err := artifact.AppendRecord(dir, "a-change", meta.Crossing{At: today(), Stage: stage, Object: "SPEC-001", Note: note}); err != nil {
			t.Fatal(err)
		}
	}
	add("admission", "admitted")
	add("execution", mendNote+"the border is missing")
	add("stopped", "stopped in area 4")
	if got, _ := mendOf(dir); got != "the border is missing" {
		t.Errorf("resumed with %q", got)
	}
	add("admission", "admitted again")
	if got, _ := mendOf(dir); got != "" {
		t.Errorf("an admitted mend is resumed with again: %q", got)
	}
}

// A change that landed and could not be offered for review — the token
// could not push, say — is resumed only to offer it: its commit is pushed
// to its branch and the pull request opened, and nothing is carried again.
func TestALandingNotOfferedIsOfferedWhenResumed(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	bare, repo := t.TempDir(), t.TempDir()
	git := func(dir string, args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git(bare, "init", "--quiet", "--bare", "--initial-branch=main")
	git(repo, "init", "--quiet", "--initial-branch=main")
	const origin = "https://github.com/acme/tool.git"
	git(repo, "remote", "add", "origin", origin)
	git(repo, "config", "url."+bare+".insteadOf", origin)
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(repo, "add", ".")
	git(repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "--quiet", "-m", "first")
	git(repo, "push", "--quiet", "origin", "main")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "--quiet", "-am", "Greet the person")
	commit := git(repo, "rev-parse", "HEAD")

	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /user":
			w.Write([]byte(`{"id": 7, "login": "ada"}`))
		case "POST /repos/acme/tool/pulls":
			w.WriteHeader(http.StatusCreated)
			w.Write([]byte(`{"html_url": "https://github.com/acme/tool/pull/1"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()

	dir := filepath.Join(repo, "changes", "greet")
	if err := artifact.Save(dir, artifact.Intent, meta.Intent{Schema: meta.SchemaVersion, ID: "INT-001", Name: "greet", Statement: "Greet the person", Status: meta.Open}); err != nil {
		t.Fatal(err)
	}
	landed := meta.Landing{Schema: meta.SchemaVersion, Name: "greet", Commit: commit,
		Entries: []meta.Entry{{Order: 1, Unit: "WU-001-01", VerdictState: "settled", StillValid: "yes", EnteredAt: "2026-12-06", Invalidated: "nothing"}}}
	if err := artifact.Save(dir, artifact.Landing, landed); err != nil {
		t.Fatal(err)
	}
	cfg := Config{GitHub: &github.Client{Token: "t", API: api.URL}, Person: "a test"}
	run, err := Resume(cfg, repo, dir, func() {})
	if err != nil {
		t.Fatal(err)
	}
	if err := run.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := git(bare, "show", "iflow/greet:a.txt"); got != "two" {
		t.Errorf("the branch holds %q, not what the landing's commit %s made", got, commit)
	}
	var doc meta.Landing
	if ok, err := artifact.LoadJSON(dir, artifact.Landing, &doc); !ok || err != nil || doc.PullRequest != "https://github.com/acme/tool/pull/1" {
		t.Fatalf("the landing says %+v (%v)", doc, err)
	}
	if _, err := Resume(cfg, repo, dir, func() {}); err == nil {
		t.Error("a change offered already is resumed again")
	}
}
