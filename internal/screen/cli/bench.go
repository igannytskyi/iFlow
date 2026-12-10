package cli

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/igannytskyi/iflow/internal/method/gate"
	"github.com/igannytskyi/iflow/internal/service"
	"github.com/igannytskyi/iflow/internal/service/protocol"
	"github.com/igannytskyi/iflow/internal/tuning"
)

// suite is the reference tasks the framework is measured by.
type suite struct {
	About string      `json:"about"`
	Tasks []benchTask `json:"tasks"`
	// Times is how many times each task is carried, where --times does not
	// say: once, unless the suite asks for more.
	Times int `json:"times,omitempty"`
}

// benchTask is one reference task: an intent carried on a fresh copy of an
// estate, and what it should come to — landed, or holds when what it asks
// is true already.
type benchTask struct {
	Name      string `json:"name"`
	Estate    string `json:"estate"`
	Statement string `json:"statement"`
	Expect    string `json:"expect,omitempty"`
	// Commit, where given, makes the estate the framework's own repository
	// as it stood at that commit: a task the size of real work, on code that
	// does not move under it from one run to the next.
	Commit string `json:"commit,omitempty"`
	// Judge, where given, is the right outcome known: the tests a person
	// wrote with the change they made, laid over what landed and run.
	Judge *benchJudge `json:"judge,omitempty"`
}

// benchJudge is what a task's right outcome is known by: the change a
// person made for the same intent, at From, and the tests they wrote with
// it. What landed is right when those tests, laid over it, pass.
type benchJudge struct {
	From  string   `json:"from"`
	Tests []string `json:"tests"`
	Run   []string `json:"run"`
}

// problems is what keeps the suite from being carried, each said: a task
// that asks for nothing, names no estate there, is named twice or expects
// what no run comes to; a right outcome with no commit to start from or
// nothing to judge by, or whose commit or tests are not in the framework's
// history, which has tells.
func (s suite) problems(dir string, has func(rev string) bool) []string {
	var out []string
	names := map[string]bool{}
	for _, task := range s.Tasks {
		if names[task.Name] {
			out = append(out, task.Name+" is named twice")
		}
		names[task.Name] = true
		if task.Statement == "" {
			out = append(out, task.Name+" asks for nothing")
		}
		if st, err := os.Stat(filepath.Join(dir, task.Estate)); err != nil || !st.IsDir() {
			out = append(out, fmt.Sprintf("%s: no estate %s", task.Name, task.Estate))
		}
		if task.Expect != "" && task.Expect != "landed" && task.Expect != "holds" {
			out = append(out, fmt.Sprintf("%s expects %q, neither landed nor holds", task.Name, task.Expect))
		}
		j := task.Judge
		if j == nil {
			continue
		}
		if task.Commit == "" || j.From == "" || len(j.Tests) == 0 || len(j.Run) == 0 {
			out = append(out, task.Name+": a right outcome with no commit to start from, or nothing to judge by")
			continue
		}
		for _, rev := range append([]string{task.Commit + "^{commit}", j.From + "^{commit}"}, prefixed(j.From+":", j.Tests)...) {
			if !has(rev) {
				out = append(out, fmt.Sprintf("%s: %s is not in the framework's history", task.Name, rev))
			}
		}
	}
	return out
}

// prefixed is every s, after p.
func prefixed(p string, s []string) []string {
	out := make([]string, len(s))
	for i, x := range s {
		out[i] = p + x
	}
	return out
}

// inHistory says whether rev names an object in the repository at dir.
func inHistory(dir, rev string) bool {
	return exec.Command("git", "-C", dir, "cat-file", "-e", rev).Run() == nil
}

// benchResult is one task carried: what it came to and what it took. One
// line of .estate/bench.jsonl.
type benchResult struct {
	At      string            `json:"at"`
	Commit  string            `json:"commit"`
	Label   string            `json:"label,omitempty"`
	Set     map[string]string `json:"set,omitempty"`
	Task    string            `json:"task"`
	Expect  string            `json:"expect"`
	Outcome string            `json:"outcome"`
	Why     string            `json:"why,omitempty"`
	OK      bool              `json:"ok"`
	USD     float64           `json:"usd"`
	In      int               `json:"in"`
	Out     int               `json:"out"`
	Calls   int               `json:"calls"`
	Seconds float64           `json:"seconds"`
	// Kept is where a task that did not come to what it should was left;
	// Failures, the steps of its run that said what failed.
	Kept     string   `json:"kept,omitempty"`
	Failures []string `json:"failures,omitempty"`
	// Tape is where every answer the models gave was recorded; Replayed,
	// the tape a replayed run answered from instead.
	Tape     string `json:"tape,omitempty"`
	Replayed string `json:"replayed,omitempty"`
	// Docs is what its specification and plan came to.
	Docs *docStats `json:"docs,omitempty"`
	// Asked is how many times the person was asked something: each a
	// question the bench answered yes, which a person would have read.
	Asked int `json:"asked"`
	// Right is whether what landed passed the tests of the right outcome,
	// where the task knows one; Judged, what they said where they failed.
	Right  *bool  `json:"right,omitempty"`
	Judged string `json:"judged,omitempty"`
}

// tapeRun is what a run of the bench was made with, kept beside its tapes,
// so that a replay is made the same way.
type tapeRun struct {
	Commit string            `json:"commit"`
	Label  string            `json:"label,omitempty"`
	Set    map[string]string `json:"set,omitempty"`
	Tasks  []string          `json:"tasks"`
}

// Bench carries every reference task — or those named with --only — with
// every question answered yes, each on a fresh copy of its estate, and says
// how many came to what they should, at what cost. --set varies the run:
// review=N rounds of review, attempts=N one-shot answers before the agent,
// repeat=once to set a claim to repeat against its kept evidence. Results
// are appended to .estate/bench.jsonl under the framework, labelled with
// --label, so that variants can be set side by side.
func (app *App) Bench(ctx context.Context, args []string) int {
	home := gate.Home()
	file := filepath.Join(home, "examples", "bench.json")
	var only []string
	set := map[string]string{}
	label, parallel, replay, keep, times := "", 2, "", false, 0
	usage := func(why string) int {
		if why != "" {
			fmt.Fprintln(app.Out, why)
		}
		fmt.Fprintln(app.Out, "usage: iflow bench [--suite file] [--only a,b] [--set review=1,attempts=1,pack=32000,repeat=once,spec=full] [--label name] [--parallel n] [--times n] [--replay <tapes>] [--keep]")
		return Misused
	}
	for i := 0; i < len(args); i++ {
		flag := args[i]
		if flag == "--keep" {
			keep = true // a task that landed is kept too, to be read
			continue
		}
		// Every other flag takes a value: one left without it is refused,
		// never read as empty — an empty --replay is a paid run of the
		// models, not a replay.
		if i+1 >= len(args) || strings.HasPrefix(args[i+1], "--") {
			return usage(flag + ": a value is wanted")
		}
		i++
		v := args[i]
		switch flag {
		case "--suite":
			file = v
		case "--only":
			only = strings.Split(v, ",")
		case "--label":
			label = v
		case "--replay":
			replay = v
		case "--parallel", "--times":
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 {
				return usage(flag + ": a number, one or more")
			}
			if flag == "--parallel" {
				parallel = n
			} else {
				times = n
			}
		case "--set":
			for _, kv := range strings.Split(v, ",") {
				if k, v, ok := strings.Cut(kv, "="); ok {
					set[k] = v
				}
			}
		default:
			return usage("")
		}
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return app.fatal(err)
	}
	var s suite
	if err := json.Unmarshal(b, &s); err != nil {
		return app.fatal(fmt.Errorf("%s: %w", file, err))
	}
	// A replay is made as the run it replays was: its tasks, its settings,
	// and every answer from its tapes.
	if replay != "" {
		// The tapes are read by the service, whose working directory is
		// not the person's: the path is the person's, made whole here.
		abs, err := filepath.Abs(replay)
		if err != nil {
			return app.fatal(err)
		}
		replay = abs
		b, err := os.ReadFile(filepath.Join(replay, "run.json"))
		if err != nil {
			return app.fatal(fmt.Errorf("%s holds no recorded run: %w", replay, err))
		}
		var was tapeRun
		if err := json.Unmarshal(b, &was); err != nil {
			return app.fatal(err)
		}
		if len(only) == 0 {
			only = was.Tasks
		}
		set = was.Set
		if label == "" {
			label = "replay of " + filepath.Base(replay)
		}
	}
	if problems := s.problems(filepath.Dir(file), func(rev string) bool { return inHistory(home, rev) }); len(problems) > 0 {
		fmt.Fprintln(app.Out, file+" cannot be carried:\n  "+strings.Join(problems, "\n  "))
		return Misused
	}
	times = cmp.Or(times, s.Times, 1)
	var tasks []benchTask
	for _, t := range s.Tasks {
		if len(only) == 0 || slices.Contains(only, t.Name) {
			if t.Expect == "" {
				t.Expect = "landed"
			}
			tasks = append(tasks, t)
		}
	}
	// Each carried times over, each time on its own copy and its own tape.
	type carry struct {
		task benchTask
		tape string
	}
	var carries []carry
	for _, t := range tasks {
		for k := range times {
			tape := t.Name
			if times > 1 {
				tape = fmt.Sprintf("%s-%d", t.Name, k+1)
			}
			carries = append(carries, carry{t, tape})
		}
	}
	v, err := varyOf(set)
	if err != nil {
		return app.fatal(err)
	}
	commit := gitHead(home)
	// Every answer is recorded, by task, beside what the run was made with.
	tapes := filepath.Join(home, ".estate", "tapes", time.Now().Format("2006-01-02T15-04-05")+"-"+strings.ReplaceAll(cmp.Or(label, "run"), " ", "-"))
	if replay == "" {
		names := make([]string, len(tasks))
		for i, t := range tasks {
			names[i] = t.Name
		}
		if err := os.MkdirAll(tapes, 0o755); err != nil {
			return app.fatal(err)
		}
		was, _ := json.MarshalIndent(tapeRun{Commit: commit, Label: label, Set: set, Tasks: names}, "", "  ")
		if err := os.WriteFile(filepath.Join(tapes, "run.json"), was, 0o644); err != nil {
			return app.fatal(err)
		}
		fmt.Fprintf(app.Out, "  every answer is recorded under %s\n", tapes)
	}
	// Every task is carried by the service, as every run is: shown where
	// the person looks — the window, iflow tui — while it is carried. It is
	// this machine's service, whatever service the screens speak to: the
	// suite, its estates and its tapes are files here, and a path of this
	// machine names nothing on another.
	var followMu sync.Mutex
	following := map[string]chan struct{}{}
	c, err := service.Connect(ctx, app.bounds().Service, protocol.Socket(), "iflow bench", func(run string) {
		followMu.Lock()
		moved := following[run]
		followMu.Unlock()
		if moved != nil {
			select {
			case moved <- struct{}{}:
			default:
			}
		}
	})
	if err != nil {
		return app.fatal(err)
	}
	defer c.Close()
	follow := func(run string) <-chan struct{} {
		moved := make(chan struct{}, 1)
		followMu.Lock()
		following[run] = moved
		followMu.Unlock()
		return moved
	}
	fmt.Fprintln(app.Out, "  carried by the service: the window and iflow tui show each task while it is carried")
	results := make([]benchResult, len(carries))
	sem := make(chan struct{}, max(parallel, 1))
	var wg sync.WaitGroup
	for i, cr := range carries {
		t := cr.task
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			estate := filepath.Join(filepath.Dir(file), t.Estate)
			if t.Commit != "" {
				estate = home
			}
			tv := v
			if replay != "" {
				tv.Replay = filepath.Join(replay, cr.tape+".jsonl")
			} else {
				tv.Record = filepath.Join(tapes, cr.tape+".jsonl")
			}
			results[i] = benchOne(ctx, c, follow, home, estate, t, keep, tv, app.bounds().Agent.Filled().SuiteTime.D())
			results[i].Commit, results[i].Label, results[i].Set = commit, label, set
			if replay != "" {
				results[i].Replayed = tv.Replay
			} else {
				results[i].Tape = tv.Record
			}
			r := results[i]
			fmt.Fprintf(app.Out, "  %-18s %-8s %-6v $%.3f  %7d in  %6d out  %4.0fs  %s\n", r.Task, r.Outcome, r.OK, r.USD, r.In, r.Out, r.Seconds, clipLine(r.Why, 90))
			if d := r.Docs; d != nil {
				fmt.Fprintf(app.Out, "  %-18s spec %d words, written %d (%d after review, %d blocking of %d found) in %.0fs; plan written %d (%d after review, %d blocking of %d) in %.0fs\n",
					"", d.SpecWords, d.SpecWrites, d.SpecMends, d.SpecBlocking, d.SpecFindings, d.Seconds[1], d.PlanWrites, d.PlanMends, d.PlanBlocking, d.PlanFindings, d.Seconds[2])
			}
			if r.Right != nil && !*r.Right {
				fmt.Fprintf(app.Out, "  %-18s not the right outcome: %s\n", "", clipLine(r.Judged, 160))
			}
			if r.Kept != "" {
				fmt.Fprintf(app.Out, "  %-18s kept at %s\n", "", r.Kept)
			}
			// What stopped it, as its steps said, where it did not come to
			// what it should: a run in CI leaves nothing else to read.
			for _, why := range r.Failures {
				fmt.Fprintf(app.Out, "  %-18s ! %s\n", "", why)
			}
		})
	}
	wg.Wait()
	if err := appendResults(filepath.Join(home, ".estate", "bench.jsonl"), results); err != nil {
		fmt.Fprintln(app.Err, err)
	}
	var ok int
	var usd, secs float64
	var in, out int
	for _, r := range results {
		if r.OK {
			ok++
		}
		usd, in, out, secs = usd+r.USD, in+r.In, out+r.Out, secs+r.Seconds
	}
	fmt.Fprintf(app.Out, "\n  %d of %d as expected; $%.3f, %d tokens in, %d out, %.0fs of work\n", ok, len(results), usd, in, out, secs)
	if times > 1 || slices.ContainsFunc(tasks, func(t benchTask) bool { return t.Judge != nil }) {
		fmt.Fprint(app.Out, "\n  per intent:\n")
		for _, p := range perIntent(results) {
			fmt.Fprintf(app.Out, "  %-24s %s\n", p.task, p)
		}
	}
	if ok < len(results) {
		return Failed
	}
	return OK
}

// varyOf is what --set names, as the service carries a run with it.
func varyOf(set map[string]string) (protocol.RunVary, error) {
	var v protocol.RunVary
	for k, val := range set {
		number := func() (int, error) {
			n, err := strconv.Atoi(val)
			if err != nil || n < 1 {
				return 0, fmt.Errorf("%s=%s: a number, one or more", k, val)
			}
			return n, nil
		}
		var err error
		switch k {
		case "author":
			v.Author = val
		case "reviewer":
			v.Reviewer = val
		case "planner":
			v.Planner = val
		case "executor":
			v.Executor = val
		case "stronger":
			v.Stronger = val
		case "review":
			v.Review, err = number()
		case "attempts":
			v.Attempts, err = number()
		case "pack":
			v.Pack, err = number()
		case "division":
			if val != "one" && val != "units" && val != "whole" {
				err = fmt.Errorf("division=%s: one — one unit, derived, where it fits one agent — units, or whole — one unit, planned, whatever its size", val)
			}
			v.Division = val
		case "spec":
			if val != "short" && val != "full" {
				err = fmt.Errorf("spec=%s: short, or full — the product requirements, design and request for comments together", val)
			}
			v.Spec = val
		case "repeat":
			if val != "once" && val != "twice" {
				err = fmt.Errorf("repeat=%s: once or twice", val)
			}
			v.Repeat = val
		default:
			err = fmt.Errorf("--set %s: not something the bench varies (review, attempts, pack, repeat, division, spec, author, reviewer, planner, executor, stronger)", k)
		}
		if err != nil {
			return v, err
		}
	}
	return v, nil
}

// benchOne has the service carry one task on a fresh copy of its estate,
// with v, every question answered yes.
func benchOne(ctx context.Context, c *service.Client, follow func(run string) <-chan struct{}, home, estate string, t benchTask, keep bool, v protocol.RunVary, within time.Duration) (res benchResult) {
	res = benchResult{At: time.Now().Format(time.RFC3339), Task: t.Name, Expect: t.Expect}
	dir, err := os.MkdirTemp("", "iflow-bench-"+t.Name+"-")
	if err != nil {
		res.Outcome, res.Why = "broken", err.Error()
		return res
	}
	repo := filepath.Join(dir, filepath.Base(estate))
	// A task that came to what it should leaves nothing; one that did not
	// is kept where it ran, its change folder and all, to be read.
	defer func() {
		if res.OK && !keep {
			os.RemoveAll(dir)
		} else {
			res.Kept = repo
		}
	}()
	if err := lay(estate, repo, t.Commit); err != nil {
		res.Outcome, res.Why = "broken", err.Error()
		return res
	}
	if exec.Command("git", "-C", repo, "init", "-q").Run() == nil {
		_ = exec.Command("git", "-C", repo, "add", "-A").Run()
		_ = exec.Command("git", "-C", repo, "-c", "user.name=bench", "-c", "user.email=bench@localhost", "commit", "-qm", "estate").Run()
	}
	began := time.Now()
	id, err := c.Start(ctx, protocol.StartParams{Project: repo, Statement: t.Statement, Vary: &v})
	if err != nil {
		res.Outcome, res.Why = "broken", err.Error()
		return res
	}
	moved := follow(id)
	if err := c.Watch(ctx, id); err != nil {
		res.Outcome, res.Why = "broken", err.Error()
		return res
	}
	answered := 0
	var s service.State
	for {
		var ok bool
		if s, ok = c.Run(id); ok {
			if s.Question != "" && s.Asked != answered {
				answered = s.Asked
				res.Asked++
				if err := c.AcceptAs(ctx, id, "the bench, which answers yes"); err != nil {
					res.Outcome, res.Why = "broken", err.Error()
					return res
				}
			}
			if s.Finished {
				break
			}
		}
		select {
		case <-moved:
		case <-time.After(tuning.Timings().Told.D()): // what was told while it was being started
		case <-c.Done():
			res.Outcome, res.Why = "broken", "the service ended while the task was carried"
			return res
		case <-ctx.Done():
			// Interrupted, the bench measures nothing: the task is stopped.
			_ = c.Stop(context.Background(), id)
			res.Outcome, res.Why = "broken", "the bench was interrupted"
			return res
		}
	}
	res.Seconds = time.Since(began).Seconds()
	res.USD, res.In, res.Out = s.Spent.CostUSD, s.Spent.Input+s.Spent.CacheRead+s.Spent.CacheWrite, s.Spent.Output
	if b, err := os.ReadFile(filepath.Join(s.Dir, "costs.jsonl")); err == nil {
		res.Calls = strings.Count(string(b), "\n")
	}
	if s.Dir != "" {
		d := docStatsOf(s.Dir)
		res.Docs = &d
	}
	switch s.Outcome {
	case protocol.EndLanded:
		res.Outcome = "landed"
	case protocol.EndHolds:
		res.Outcome = "holds"
	default:
		res.Outcome, res.Why = "stopped", cmp.Or(s.Error, string(s.Outcome))
	}
	res.OK = res.Outcome == t.Expect
	if t.Judge != nil && res.Outcome == "landed" {
		right, said := judge(ctx, home, repo, *t.Judge, within)
		res.Right, res.Judged = &right, said
		res.OK = res.OK && right
	}
	// What the run said, step by step, is kept beside a run that did not
	// come to what it should: a run stopped before its change was written
	// leaves no other word of why.
	if !res.OK {
		var b strings.Builder
		for _, st := range s.Steps {
			mark := " "
			if st.Bad {
				mark = "!"
				res.Failures = append(res.Failures, fmt.Sprintf("%d  %s", st.Area, st.Text))
			}
			fmt.Fprintf(&b, "%s %d  %s\n", mark, st.Area, st.Text)
		}
		_ = os.WriteFile(filepath.Join(dir, "steps.txt"), []byte(b.String()), 0o644)
	}
	return res
}

func appendResults(path string, results []benchResult) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	for _, r := range results {
		b, err := json.Marshal(r)
		if err != nil {
			return err
		}
		if _, err := f.Write(append(b, '\n')); err != nil {
			return err
		}
	}
	return nil
}

func gitHead(dir string) string {
	out, err := exec.Command("git", "-C", dir, "rev-parse", "--short", "HEAD").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func clipLine(s string, n int) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

// lay puts the estate at repo: a copy of the folder, or, for a commit, the
// repository at estate as it stood at that commit, with its history to
// there, as a person's repository has it — tests may read the history, and
// one that reads it passes in the person's repository and must here. The
// copy is on branch main and has no remote: nothing a task does reaches the
// repository it was copied from.
func lay(estate, repo, commit string) error {
	if commit == "" {
		if out, err := exec.Command("cp", "-R", estate, repo).CombinedOutput(); err != nil {
			return errors.New(strings.TrimSpace(string(out)))
		}
		return nil
	}
	for _, args := range [][]string{
		{"clone", "-q", "--no-checkout", estate, repo},
		{"-C", repo, "checkout", "-q", "-B", "main", commit},
		{"-C", repo, "remote", "remove", "origin"},
	} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			return fmt.Errorf("the estate at %s could not be laid: git %s: %s", commit, strings.Join(args, " "), strings.TrimSpace(string(out)))
		}
	}
	return nil
}

// judge lays the tests of the right outcome, as they stood at j.From in the
// framework's repository at home, over what landed at repo, and runs them:
// whether they pass, and, where not, the end of what they said.
func judge(ctx context.Context, home, repo string, j benchJudge, within time.Duration) (bool, string) {
	for _, f := range j.Tests {
		b, err := exec.Command("git", "-C", home, "show", j.From+":"+f).Output()
		if err != nil {
			return false, fmt.Sprintf("%s at %s could not be read: %v", f, j.From, err)
		}
		dst := filepath.Join(repo, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return false, err.Error()
		}
		if err := os.WriteFile(dst, b, 0o644); err != nil {
			return false, err.Error()
		}
	}
	if len(j.Run) == 0 {
		return false, "the judge names nothing to run"
	}
	ctx, cancel := context.WithTimeout(ctx, within)
	defer cancel()
	cmd := exec.CommandContext(ctx, j.Run[0], j.Run[1:]...)
	cmd.Dir = repo
	out, err := cmd.CombinedOutput()
	if err != nil {
		return false, strings.TrimSpace(lastLinesOf(string(out), 12))
	}
	return true, ""
}

// intentSum is one task's runs summed: how many landed, how many came to the
// right outcome where one is known, what they cost and took, and how often
// the person was asked.
type intentSum struct {
	task                    string
	runs, ok, landed, right int
	judged                  bool
	usd, minutes, asked     float64
}

func (p intentSum) String() string {
	right := ""
	if p.judged {
		right = fmt.Sprintf(", right %d", p.right)
	}
	return fmt.Sprintf("%d of %d as expected (landed %d%s); per run $%.3f, %.1f min, %.1f question(s) to the person",
		p.ok, p.runs, p.landed, right, p.usd/float64(p.runs), p.minutes/float64(p.runs), p.asked/float64(p.runs))
}

// perIntent sums results by task, in the order the tasks first appear.
func perIntent(results []benchResult) []intentSum {
	var out []intentSum
	for _, r := range results {
		i := slices.IndexFunc(out, func(p intentSum) bool { return p.task == r.Task })
		if i < 0 {
			out = append(out, intentSum{task: r.Task})
			i = len(out) - 1
		}
		p := &out[i]
		p.runs++
		if r.OK {
			p.ok++
		}
		if r.Outcome == "landed" {
			p.landed++
		}
		if r.Right != nil {
			p.judged = true
			if *r.Right {
				p.right++
			}
		}
		p.usd += r.USD
		p.minutes += r.Seconds / 60
		p.asked += float64(r.Asked)
	}
	return out
}
