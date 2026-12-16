package flow

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/igannytskyi/iflow/internal/agent/harness"
	"github.com/igannytskyi/iflow/internal/agent/llm"
	"github.com/igannytskyi/iflow/internal/console"
	"github.com/igannytskyi/iflow/internal/estate"
	"github.com/igannytskyi/iflow/internal/language"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/method/meta"
	"github.com/igannytskyi/iflow/internal/sandbox"
)

// codeScope is every file the units of the plan may change, in plan order,
// each once.
func (r *Run) codeScope() []string {
	var out []string
	for _, u := range r.units {
		for _, p := range u.scope {
			if !slices.Contains(out, p) {
				out = append(out, p)
			}
		}
	}
	return out
}

// holds is a unit's tests that pass on the estate as it stood: what they
// judge is true already.
type holds struct {
	unit  string
	tests []string
}

func (h *holds) Error() string {
	return h.unit + ": its tests " + strings.Join(h.tests, ", ") + " pass on the estate as it stands"
}

// testsLeave is a unit whose tests, run by its check, wrote files into the
// estate outside its scope: the tests' doing, to be mended, not the unit's
// edits.
type testsLeave struct {
	unit  string
	files []string
}

func (t *testsLeave) Error() string {
	return t.unit + "'s tests leave " + strings.Join(t.files, ", ") + " in the estate when they run"
}

// leftByTests is those of outside — files new since before — that running
// the unit's checks in ws again makes again: what its tests write where
// they run. Each is taken away first; what the run makes is taken away
// after, as it is not the change's. stands is whether the checks pass with
// them gone: what is not made again was then left by the tests as they were
// before they were mended, and nothing of the change needs it.
func (r *Run) leftByTests(ctx context.Context, ws string, before map[string][32]byte, outside []string, checks [][]string) (left []string, stands bool) {
	if len(checks) == 0 {
		return nil, false
	}
	for _, p := range outside {
		if _, was := before[p]; was {
			return nil, false // an edit of what was there is the agent's
		}
	}
	for _, p := range outside {
		_ = os.Remove(filepath.Join(ws, filepath.FromSlash(p)))
	}
	bounded, cancel := context.WithTimeout(ctx, r.cfg.Bounds.Agent.Filled().SuiteTime.D())
	defer cancel()
	stands = true
	for _, cmd := range checks {
		ok, _, _ := sandbox.Run(bounded, ws, cmd)
		stands = stands && ok
	}
	for _, p := range outside {
		if _, err := os.Stat(filepath.Join(ws, filepath.FromSlash(p))); err == nil {
			left = append(left, p)
			_ = os.Remove(filepath.Join(ws, filepath.FromSlash(p)))
		}
	}
	return left, stands
}

// sentBack is a decision a later step cannot build on: the change goes back
// to the area that made it — its specification (1) or its plan (2) — with
// why, once a run for each.
type sentBack struct {
	area      int
	unit, why string
}

func (e *sentBack) Error() string {
	return fmt.Sprintf("%s: sent back to area %d — %s", e.unit, e.area, e.why)
}

// carried is one unit carried out: its candidate, where it is kept, how the
// executor ended, and what it changed.
type carried struct {
	ca, store string
	res       harness.Result
	paths     []string
	tests     []meta.TestRecord // its part of the ledger
	// checks is what its agent's check ran, in order.
	checks [][]string
}

// carry hands one unit to its agent in a copy of the estate holding the
// candidates it is carried on, and keeps what comes of it as a candidate.
func (r *Run) carry(ctx context.Context, i int, on []onto, prof profile, ok bool) (carried, error) {
	u := r.units[i]
	ctx = console.As(ctx, u.id) // what its agent and its checks say is the unit's
	c := carried{ca: r.id("CA", i+1)}
	overlays := make([]string, len(on))
	for k, o := range on {
		overlays[k] = o.files
	}
	ws, done, err := r.workspace(ctx, overlays)
	if err != nil {
		return c, fmt.Errorf("a workspace could not be made: %v", err)
	}
	defer done()
	before, err := harness.Manifest(ws)
	if err != nil {
		return c, fmt.Errorf("the workspace could not be read: %v", err)
	}
	c.store = filepath.Join(r.dir, "candidates", c.ca)
	if err := os.MkdirAll(c.store, 0o755); err != nil {
		return c, fmt.Errorf("%s: the candidate could not be kept: %v", u.id, err)
	}
	scope := u.scope
	if i == len(r.units)-1 {
		// The last unit completes the change: the whole suite must pass
		// after it, and what keeps it from passing may be in any file the
		// change writes. It may mend all of them — never taking out a test
		// another unit wrote to judge a criterion.
		scope = r.codeScope()
	}
	asked, left := r.goal(u), filepath.Join(r.dir, leftDir, c.ca)
	resumed, err := goOn(left, ws, asked, before)
	if err != nil {
		return c, fmt.Errorf("%s: what was left of it could not be laid: %v", u.id, err)
	}
	if resumed {
		r.say(4, u.id, "%s goes on from what its agent had written when it was cut off", u.id)
	}
	res, err := r.byAgent(ctx, i, ws, on, scope, prof, ok, resumed, &c)
	c.res = res
	if res.Terminal == harness.FailedSubstrate || res.Terminal == harness.Cancelled {
		if kept := leaveOff(left, ws, asked, scope, before); kept != nil {
			r.say(4, u.id, "%s: what its agent had written could not be kept: %v", u.id, kept)
		}
	} else {
		_ = os.RemoveAll(left) // it ended by itself: what it wrote is judged
	}
	if err != nil {
		return c, err
	}
	r.stillHeld(u.id, ws)
	// The ledger is the unit's answer, not part of the change: read, held
	// to what was written, and taken out of the copy. A unit that writes no
	// new test file keeps none: what it serves, the tests of the units
	// before it judge.
	var breaks []string
	own := r.testsOf(u)
	if len(own.scope) > 0 {
		c.tests, breaks = r.readLedger(ws, own)
	}
	_ = os.Remove(filepath.Join(ws, LedgerFile))
	changes, err := harness.Since(ws, before)
	if err != nil {
		return c, fmt.Errorf("%s: what changed could not be read: %v", u.id, err)
	}
	// What the agent was given beyond the unit's scope is its scope too,
	// and is said: the plan was a hint, and this is where it was wrong.
	scope = append(slices.Clone(scope), res.Widened...)
	if len(res.Widened) > 0 {
		r.say(4, u.id, "%s changed %s beyond what the plan gave it, within the specification's scope", u.id, strings.Join(res.Widened, ", "))
		r.mu.Lock()
		if r.widened == nil {
			r.widened = map[string][]string{}
		}
		r.widened[u.id] = res.Widened
		r.mu.Unlock()
	}
	var outside []string
	for _, ch := range changes {
		if !inScope(ch.Path, scope) {
			outside = append(outside, ch.Path)
		}
		c.paths = append(c.paths, ch.Path)
	}
	if keep := r.keep(u.id); keep != nil {
		// Whatever wrote the files — an executor that writes them itself
		// among them — a test another unit wrote to judge a criterion is not
		// taken out.
		for _, ch := range changes {
			b, err := os.ReadFile(filepath.Join(ws, filepath.FromSlash(ch.Path)))
			if err != nil {
				b = nil
			}
			if why := keep(ch.Path, b); why != "" {
				return c, fmt.Errorf("%s: %s; the candidate is refused", u.id, why)
			}
		}
	}
	if len(outside) > 0 {
		// Files its check's run makes again are its tests' doing, not its
		// edits: a test that writes where it runs, to be mended.
		left, stands := r.leftByTests(ctx, ws, before, outside, c.checks)
		if len(left) > 0 {
			return c, &testsLeave{unit: u.id, files: left}
		}
		if !stands {
			return c, fmt.Errorf("%s changed %s, outside its scope; the candidate is refused", u.id, strings.Join(outside, ", "))
		}
		gone := func(p string) bool { return slices.Contains(outside, p) }
		changes = slices.DeleteFunc(changes, func(ch harness.Change) bool { return gone(ch.Path) })
		c.paths = slices.DeleteFunc(c.paths, gone)
		r.say(4, u.id, "%s: %s, left by an earlier run of its tests, taken away: the check passes without", u.id, strings.Join(outside, ", "))
	}
	// A unit that changes nothing wrote no tests either: where it has tests
	// to write, it is not done.
	if res.Terminal != harness.Candidate || len(changes) == 0 && len(own.scope) > 0 {
		return c, fmt.Errorf("%s ended %s with %d change(s): %s", u.id, res.Terminal, len(changes), res.Summary)
	}
	if len(breaks) > 0 {
		return c, fmt.Errorf("%s wrote tests whose ledger does not hold: %s", u.id, strings.Join(breaks, "; "))
	}
	if prof.Format != nil {
		// Form is not the agent's to spend turns on: what it wrote is put in
		// the estate's one form before it is kept, and what cannot be is
		// left as written, for the check to say why.
		var written []string
		for _, ch := range changes {
			if !ch.Gone {
				written = append(written, ch.Path)
			}
		}
		if cmd := prof.Format(written); cmd != nil {
			_, _, _ = sandbox.Run(ctx, ws, sandbox.Resolve(ws, cmd))
		}
	}
	if err := harness.Keep(ws, changes, filepath.Join(c.store, "files")); err != nil {
		return c, fmt.Errorf("%s: the candidate could not be kept: %v", u.id, err)
	}
	_ = os.WriteFile(filepath.Join(c.store, "summary.txt"), []byte(res.Summary+"\n"), 0o644)
	if ok && len(own.scope) > 0 {
		if err := r.judgesSomething(ctx, u, c, ws, prof); err != nil {
			return c, err
		}
	}
	r.mu.Lock()
	r.cands[u.id] = filepath.Join(c.store, "files")
	r.ledger = append(slices.DeleteFunc(r.ledger, func(t meta.TestRecord) bool { return t.Unit == u.id }), c.tests...)
	r.mu.Unlock()
	r.say(4, c.ca, "%s: %s — %s", c.ca, strings.Join(c.paths, ", "), res.Summary)
	return c, nil
}

// byAgent hands a unit to the executor's agent in ws, handed what its copy
// of the estate holds, and says what came of it. resumed is whether ws
// holds what an agent before it had written when it was cut off.
func (r *Run) byAgent(ctx context.Context, i int, ws string, on []onto, scope []string, prof profile, ok, resumed bool, c *carried) (harness.Result, error) {
	u := r.units[i]
	// What the agent is handed, and what it asks of the estate as it works,
	// is the copy it works in: the estate with exactly the candidates it is
	// carried on, and no others.
	here := r.cfg.Estate.Repo(r.repo).Over(ws)
	goal := r.goal(u)
	if own := r.testsOf(u); len(own.scope) > 0 {
		goal += ledgerAsk(own)
	}
	if resumed {
		goal += leftAsk
	}
	scope = append(slices.Clone(scope), LedgerFile)
	pack := r.pack(u, here, on, r.cfg.packBudget()-estate.Tokens(goal))
	handed := estate.Tokens(goal) + pack.Tokens()
	_ = os.WriteFile(filepath.Join(c.store, "pack.md"), []byte("# Goal\n\n"+goal+"\n\n"+pack.String()), 0o644)
	task := harness.Task{Workspace: ws, Goal: goal, Scope: scope, Context: pack.String(), Held: pack.Held().String(), BudgetUSD: r.left(), Resumed: resumed}
	task.Widen = func(path string) string { return r.widen(i, path) }
	if own := r.testsOf(u); ok && len(own.scope) > 0 {
		task.HoldTests = func(ctx context.Context) harness.Held { return r.holdTests(ctx, u, own, c, ws, prof) }
	}
	task.Tests = r.criterionTests(i)
	if i == len(r.units)-1 {
		task.Tests = r.newTestNames(prof)
	}
	switch {
	case !ok:
		// Without a runner, the unit's tests are judged afterwards.
	case i == len(r.units)-1:
		// The last unit completes the change: it checks the packages the
		// change touches, where its language has them — the whole suite runs
		// once, in assurance, and what it finds comes back to be mended —
		// and the whole suite where not.
		task.CheckTime = r.cfg.Bounds.Agent.Filled().SuiteTime.D()
		task.Check = sandbox.Resolve(ws, prof.Bounded(prof.Suite, task.CheckTime))
		if prof.Packages != nil {
			if cmd := prof.Packages(ws, r.touched()); cmd != nil {
				task.Check = sandbox.Resolve(ws, prof.Bounded(cmd, task.CheckTime))
			}
		}
		// The change's own tests run first: seconds, where the whole suite
		// takes minutes, and most of what fails fails there.
		// They are asked of the ledger as each check begins: the unit that
		// carries a whole change writes them itself.
		task.First = func() []string {
			if names := r.newTestNames(prof); len(names) > 0 {
				return sandbox.Resolve(ws, prof.Named(names, ws))
			}
			return nil
		}
	case len(r.criterionTests(i)) > 0:
		// The criteria it serves last are judged after it, by their own
		// tests: the estate builds, and those tests pass.
		task.First = func() []string { return sandbox.Resolve(ws, prof.Build) }
		task.Check = sandbox.Resolve(ws, prof.Named(r.criterionTests(i), ws))
	case len(prof.Build) > 0:
		task.Check = sandbox.Resolve(ws, prof.Build) // an earlier one leaves the estate building
	}
	if task.First != nil {
		if cmd := task.First(); len(cmd) > 0 {
			c.checks = append(c.checks, cmd)
		}
	}
	if len(task.Check) > 0 {
		c.checks = append(c.checks, task.Check)
	}
	if ok && i == len(r.units)-1 && prof.Report != nil && prof.Report.All != nil {
		// The last unit's check runs the estate's own tests: what failed
		// there before its edits is the estate's, never a reason the unit
		// is not done (baseline.go).
		own := func(test string) bool { return slices.Contains(r.newTestNames(prof), test) }
		var overlays []string
		for _, o := range on {
			overlays = append(overlays, o.files)
		}
		within := task.CheckTime
		if within == 0 {
			within = r.cfg.Bounds.Agent.Filled().CheckTime.D()
		}
		paths := r.touched()
		pre := &before{run: func(names []string) testRun { return beforeEdits(ctx, r.repo, overlays, prof, names, within) }}
		after := func() testRun {
			ctx, cancel := context.WithTimeout(ctx, within)
			defer cancel()
			return runAll(ctx, ws, prof, paths)
		}
		task.Judge = excusing(after, own, pre, func(names string) {
			r.say(4, u.id, "%s: the check fails only on %s, which failed before its edits too: the estate's, not the unit's", u.id, names)
		})
	}
	task.Keep = r.keep(u.id)
	task.Graph = estateGraph{repo: here, root: ws}
	// The estate's language says where its libraries can be read.
	if l, ok := language.OfEstate(r.repo); ok && l.Libraries != nil {
		task.Libraries = l.Libraries()
	}
	if ok && prof.quick != nil {
		task.Quick = func(files []string) []string {
			if cmd := prof.quick(files); cmd != nil {
				return sandbox.Resolve(ws, cmd)
			}
			return nil
		}
	}
	if l, found := language.OfScope(scope); ok && found {
		if server := l.Server(); server != nil {
			d := &diagnoser{root: ws, command: server}
			task.Diagnose = d.diagnose
			defer func() {
				ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), r.cfg.Bounds.Agent.Filled().DiagnoseTime.D())
				defer cancel()
				d.close(ctx)
			}()
		}
	}
	if ok && prof.Focus != nil {
		task.Focus = func(pattern, path string) []string { return sandbox.Resolve(ws, prof.Focus(pattern, path)) }
	}
	r.say(4, u.id, "%s handed to %s: %d tokens, of %d an agent is handed at most", u.id, r.cfg.Executor.Name(), handed, r.cfg.packBudget())
	res, err := r.cfg.Executor.Run(llm.Within(ctx, "unit "+u.id), task, func(e harness.Event) {
		if line := e.Line(); line != "" {
			console.Say(ctx, line)
		}
		r.mu.Lock()
		r.agent[u.id] = append(r.agent[u.id], e)
		r.mu.Unlock()
		r.changed()
	})
	r.spend(res.Usage)
	r.cost(artifact.Cost{Area: 4, Unit: u.id, What: "execution of " + u.id, Actor: r.cfg.Executor.Name() + " " + r.cfg.Executor.Version(),
		Turns: res.Turns, Steps: res.Steps, Handed: handed, Kept: "candidates/" + c.ca + "/pack.md", Note: res.Terminal}, res.Usage, res.Elapsed)
	r.writeTrace(c.store, u.id) // kept whether or not a candidate comes of it
	if err != nil {
		return res, fmt.Errorf("%s: the executor failed: %v", u.id, err)
	}
	if ok && (res.Terminal == harness.Exhausted || res.Terminal == harness.Terminated) {
		// A unit that spent its steps says which of the tests it was to pass
		// — the units' before it that judge its criteria; every test of the
		// change, for the last — still fail, as the runner's report names
		// them.
		names := r.criterionTests(i)
		if i == len(r.units)-1 {
			names = r.newTestNames(prof)
		}
		if len(names) > 0 {
			run := runTests(ctx, ws, prof, names)
			if failed := run.failed(names); len(failed) > 0 && run.Reported {
				r.failing(run.said())
				res.Summary = "its agent spent its steps and the change's tests " + strings.Join(failed, ", ") + " in " +
					strings.Join(r.ledgerFiles(failed), ", ") + " still fail: " + failedSaid(run, failed, 6)
			}
		}
	}
	return res, nil
}

// pack is what one unit's agent is handed of the copy it works in, within
// budget tokens: the tests it must pass, whole; the files it may change and
// those the plan says it reads, whole, or by their outline where whole would
// not fit; around them only signatures and names; and, by path alone, what
// the units before it wrote, which it can read for itself.
func (r *Run) pack(u unit, here *estate.Repo, on []onto, budget int) estate.Pack {
	var read []string
	for _, f := range u.reads {
		if !slices.Contains(read, f) && !slices.Contains(u.scope, f) {
			read = append(read, f)
		}
	}
	var before []string
	for _, o := range on {
		prev := r.units[o.unit]
		_ = filepath.WalkDir(o.files, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || d.Name() == "CHANGES" {
				return err
			}
			rel, _ := filepath.Rel(o.files, p)
			if rel = filepath.ToSlash(rel); !slices.Contains(u.scope, rel) && !slices.Contains(read, rel) {
				before = append(before, rel+"   ("+prev.id+")")
			}
			return nil
		})
	}
	p := here.PackFor(u.scope, read, budget)
	// The tests already beside its new ones, and one of them whole: how a
	// test there sets up what it judges, with the helpers it uses.
	if tests := r.testsIn(u); len(tests) > 0 {
		if d := here.TestsOutlined(tests, budget/8); d != "" {
			p.Sections = append(p.Sections, estate.Section{Title: "The tests already beside yours — build on their helpers and fakes; do not write them again", Body: d})
		}
		if d := here.TestExample(tests, budget/8); d != "" {
			p.Sections = append(p.Sections, estate.Section{Title: "A test beside yours, whole — set up what you judge as it does, with the helpers it uses", Body: d})
		}
	}
	if len(before) > 0 {
		p.Sections = append(p.Sections, estate.Section{Title: "Written by the units before you — in your copy; read what you need",
			Body: strings.Join(before, "\n")})
	}
	return p
}

func inScope(p string, scope []string) bool {
	return slices.ContainsFunc(scope, func(s string) bool {
		s = strings.TrimSuffix(s, "/")
		return p == s || strings.HasPrefix(p, s+"/")
	})
}

func (r *Run) goal(u unit) string {
	var crit []string
	for i, c := range r.spec.Criteria {
		id := r.id("CR", i+1)
		if slices.Contains(u.criteria, id) {
			crit = append(crit, fmt.Sprintf("- %s: %s (%s)", id, c.Said(), c.Criterion))
		}
	}
	brief := "## What to do: " + u.title + "\n\n" + u.brief + "\n\n## The criteria this unit serves\n\n" + strings.Join(crit, "\n")
	// Every agent builds from the same decisions — the specification's own
	// words, not a retelling of them — so that the tests and the code, written
	// apart, agree: a detail one agent would otherwise invent and another
	// invent otherwise is decided once, here.
	if d := specDecisions(r.dir); d != "" {
		brief += "\n\n## What the specification decides — build exactly this; a detail it decides is decided for every unit, and none may decide it otherwise\n\n" + d
	}
	brief += "\n\n## How a test reaches what it judges\n\n" + testSetup
	if left := r.leftOf(u.id); len(left) > 0 {
		brief += "\n\n## Why you are asked again\n\nWhen your check ran your tests, they wrote " + strings.Join(left, ", ") +
			" into the estate, outside what this unit may change, and left them there. A test makes what it needs under its own temporary folder (in Go, t.TempDir()) and leaves nothing where it runs: write the tests so."
	}
	if r.mend != "" {
		who := r.cfg.Person
		if r.mendBy != "" {
			who = r.mendBy
		}
		brief += "\n\n## Why you are asked again\n\n" + who + " read the change this unit made before it could land, and did not affirm it:\n\n" + r.mend +
			"\n\nMend exactly that; what they did not name stands as it was."
	}
	own := r.testsIn(u)
	if len(own) == 0 {
		return brief + "\n\nThis unit writes no new test: the tests the units before it wrote judge what it serves. Write the code until they and the whole suite pass; never weaken a test to make it pass."
	}
	return brief + "\n\nYou write this unit whole: the tests that decide the criteria it serves, in " + strings.Join(own, ", ") + ", and the code that passes them. Write the tests first, from the criteria alone: each judges whether its criterion's goal is reached — not how — through what a person or a caller of the estate uses, and asserts the observable outcome the criterion states, never a helper's name, a private field or an internal order of calls. " +
		"They must fail on the estate as it stood before your change — the framework runs them there, without your code, and a test that passes there judges nothing. Then write the code until they and the whole suite pass. " +
		"Never weaken a test to make it pass: where a test asks for what the criterion does not say, mend the test to say what the criterion says; where it says what the criterion says, mend the code. An independent reviewer reads every test against its criterion after you. " +
		"No test waits longer than five seconds for anything."
}

// testsIn is the new test files the unit writes: those of the
// specification's new tests in its scope.
func (r *Run) testsIn(u unit) []string {
	var out []string
	for _, f := range u.scope {
		if slices.Contains(r.spec.NewTests, f) {
			out = append(out, f)
		}
	}
	return out
}

// criterionTests is the tests the units before i wrote, the ledger says,
// to judge the criteria unit i serves too: what must still pass after it.
func (r *Run) criterionTests(i int) []string {
	crit := r.units[i].criteria
	r.mu.Lock()
	defer r.mu.Unlock()
	var names []string
	for _, t := range r.ledger {
		if t.Unit != r.units[i].id && slices.Contains(crit, t.Criterion) {
			names = append(names, t.Test)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// ledgerFiles is the files the ledger says the tests named are in.
func (r *Run) ledgerFiles(tests []string) []string {
	var files []string
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, t := range r.ledger {
		if slices.Contains(tests, t.Test) {
			files = append(files, t.File)
		}
	}
	slices.Sort(files)
	return slices.Compact(files)
}

// keep says why a file, as a unit's write left it, no longer holds a test
// another unit wrote to judge a criterion, or a test the estate had before
// the change: those a unit may change as the criteria ask, never take out —
// an estate's test only where the specification names it.
func (r *Run) keep(unit string) func(rel string, content []byte) string {
	kept := map[string][]string{}
	r.mu.Lock()
	for _, t := range r.ledger {
		if t.Unit != unit {
			kept[t.File] = append(kept[t.File], t.Test)
		}
	}
	r.mu.Unlock()
	// What the specification says is to be taken out: a test of the
	// estate's it names may go, and no other.
	said, _ := json.Marshal(r.spec)
	return func(rel string, content []byte) string {
		var have []string
		if content != nil {
			have = language.TestsDeclared(rel, content)
		}
		gone := func(names []string) []string {
			var out []string
			for _, n := range names {
				if !slices.Contains(have, n) {
					out = append(out, n)
				}
			}
			return out
		}
		if g := gone(kept[rel]); len(g) > 0 {
			return fmt.Sprintf("%s would no longer hold %s, which judge the criteria and were written by another unit: change them only as the criteria ask, and keep each; nothing was written", rel, strings.Join(g, ", "))
		}
		if r.repo == "" {
			return ""
		}
		was, err := os.ReadFile(filepath.Join(r.repo, filepath.FromSlash(rel)))
		if err != nil {
			return ""
		}
		var estate []string
		for _, n := range language.TestsDeclared(rel, was) {
			if !strings.Contains(string(said), n) {
				estate = append(estate, n)
			}
		}
		if g := gone(estate); len(g) > 0 {
			return fmt.Sprintf("%s would no longer hold %s, which the estate had before this change and which judge something it did not ask to change: keep each as it was — write your tests beside them; nothing was written", rel, strings.Join(g, ", "))
		}
		return ""
	}
}

// failedSaid is what the first n of the tests named that failed said, as
// the report holds it, each by its name.
func failedSaid(run testRun, failed []string, n int) string {
	if run.Unbuilt != "" {
		return "they do not build: " + lastLines(run.Unbuilt, 6)
	}
	var out []string
	for _, name := range failed[:min(n, len(failed))] {
		o, ok := run.Results[name]
		if !ok {
			out = append(out, name+": did not run")
			continue
		}
		out = append(out, name+": "+lastLines(strings.TrimSpace(o.Output), 4))
	}
	return strings.Join(out, "\n")
}

// specDecisions is what the specification of the change in dir decides that
// every unit builds from: its requirements, its design, its edge cases —
// and, for the tests, its test strategy — as change.md states them.
func specDecisions(dir string) string {
	b, err := os.ReadFile(filepath.Join(dir, "change.md"))
	if err != nil {
		return ""
	}
	want := []string{"Functional requirements", "Non-functional requirements", "Data model", "Interfaces", "Existing names it builds on", "Components and files", "Edge cases and errors", "Test strategy"}
	var out []string
	for _, sec := range strings.Split("\n"+string(b), "\n#") {
		heading, body, _ := strings.Cut(sec, "\n")
		title := strings.TrimSpace(strings.TrimLeft(heading, "#"))
		if slices.Contains(want, title) && strings.TrimSpace(body) != "" {
			out = append(out, "### "+title+"\n\n"+strings.TrimSpace(body))
		}
	}
	return strings.Join(out, "\n\n")
}

// newTestNames is every test the units of the change wrote, as the test
// ledger holds them.
func (r *Run) newTestNames(prof profile) []string {
	return r.ledgerTests()
}

// writeTrace keeps every step the executor took, with what each model turn
// cost, beside the candidate it produced.
func (r *Run) writeTrace(store, unit string) {
	r.mu.Lock()
	events := slices.Clone(r.agent[unit])
	r.mu.Unlock()
	_ = harness.WriteTrace(filepath.Join(store, harness.TraceFile), events)
}

// widen is why the unit i may not be given path beyond its scope, or
// "" where it may: a file of the specification's scope that nothing judges,
// and that no other unit writes unless it was carried before this one —
// what a unit carried beside it holds, it is not given.
func (r *Run) widen(i int, path string) string {
	switch {
	case !inScope(path, r.spec.Scope):
		return "it is outside the specification's scope; name it with cannot, and the specification goes back to have it"
	case slices.Contains(r.spec.NewTests, path) || slices.Contains(r.spec.SuiteTests, path) || r.declaresTests(path) || slices.ContainsFunc(r.ledgerOfAll(), func(t meta.TestRecord) bool { return t.File == path }):
		return "it judges the change, and what judges a change is never changed by it"
	}
	before := ancestors(r.dependencies(), i)
	for j, u := range r.units {
		if j != i && inScope(path, u.scope) && !before[j] {
			return fmt.Sprintf("%s writes it, carried apart from this unit", u.id)
		}
	}
	return ""
}

// ancestors is every unit i waits for, near and far.
func ancestors(deps [][]int, i int) map[int]bool {
	seen := map[int]bool{}
	var walk func(int)
	walk = func(j int) {
		for _, d := range deps[j] {
			if !seen[d] {
				seen[d] = true
				walk(d)
			}
		}
	}
	walk(i)
	return seen
}

// testsOf is the tests part of a unit as its ledger is held to it: the new
// tests it writes and the criteria of its they judge, for it also writes
// code, which no test of its judges.
func (r *Run) testsOf(u unit) unit {
	t := u
	t.scope = r.testsIn(u)
	t.criteria = slices.DeleteFunc(slices.Clone(u.criteria), func(c string) bool { return !slices.Contains(r.byTests(), c) })
	return t
}

// judgesSomething holds the tests a unit wrote with its code to fail on the
// estate as it stood, before the change — their files laid on it alone —
// or they judge nothing, whatever the code does. Written by the agent that
// writes the code, this is what keeps them from being fitted to it after
// the fact, with assurance's reading of them against the criteria.
func (r *Run) judgesSomething(ctx context.Context, u unit, c carried, ws string, prof profile) error {
	var names, files []string
	for _, t := range c.tests {
		names = append(names, t.Test)
		if !slices.Contains(files, t.File) {
			files = append(files, t.File)
		}
	}
	slices.Sort(names)
	names = slices.Compact(names)
	if len(names) == 0 {
		return fmt.Errorf("%s wrote no test this estate's runner can name", u.id)
	}
	bare, err := harness.Snapshot(r.repo)
	if err != nil {
		return fmt.Errorf("%s: a copy of the estate as it stood could not be made: %v", u.id, err)
	}
	defer os.RemoveAll(bare)
	for _, f := range files {
		b, err := os.ReadFile(filepath.Join(ws, filepath.FromSlash(f)))
		if err != nil {
			return fmt.Errorf("%s: %s could not be read: %v", u.id, f, err)
		}
		dst := filepath.Join(bare, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dst, b, 0o644); err != nil {
			return err
		}
	}
	run := runTests(ctx, bare, prof, names)
	r.cost(artifact.Cost{Area: 4, Unit: u.id, What: "the tests run against the estate as it stood", Actor: prof.Name}, llm.Usage{}, run.Took)
	_ = os.WriteFile(filepath.Join(c.store, "failing-before.txt"), []byte(run.Out), 0o644)
	if run.Unbuilt != "" {
		// What they call is not there before the change: they fail.
		r.say(4, c.ca, "the tests %s do not build on the estate as it stood, which has none of what they call: they fail before the change, as they must", strings.Join(names, ", "))
		return nil
	}
	if missed := run.notRun(names); len(missed) > 0 {
		return fmt.Errorf("%s: the estate's own runner (%s) did not run %s — they are where it does not look; it said: %s",
			u.id, prof.Name, strings.Join(missed, ", "), lastLines(run.Out, 3))
	}
	if len(run.failed(names)) == 0 {
		// What they all judge holds already.
		return &holds{unit: u.id, tests: names}
	}
	r.say(4, c.ca, "the tests %s fail against the estate as it stood, as they must", strings.Join(names, ", "))
	return nil
}

// touched is every path the change may write: the specification's scope,
// its new tests, and what any unit was let widen to.
func (r *Run) touched() []string {
	out := append(slices.Clone(r.spec.Scope), r.spec.NewTests...)
	for _, u := range r.units {
		out = append(out, u.scope...)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, w := range r.widened {
		out = append(out, w...)
	}
	return out
}

// heldTests is a unit's tests as they stood when they were held to their
// criteria, and what the reviewer found: what assurance takes as it is,
// while the tests are those it read.
type heldTests struct {
	review review
	files  map[string][]byte // path → content, as they were read
}

// holdTests holds the tests a unit says it has written, before its code:
// its ledger holds, the tests fail on the estate as it stood, and a
// reviewer who wrote neither finds nothing in them that stops them; or
// they pass on the estate as it stood, and what they judge holds already,
// which the change then answers. Otherwise they are to be mended — for as
// many rounds as a document is mended in after its review, and then let
// go on unheld: assurance reads them again with the code.
func (r *Run) holdTests(ctx context.Context, u, own unit, c *carried, ws string, prof profile) harness.Held {
	if r.heldAsTheyAre(u.id, ws) {
		return harness.Held{Stand: true}
	}
	tests, breaks := r.readLedger(ws, own)
	if len(breaks) > 0 {
		return harness.Held{Why: "the ledger does not hold: " + strings.Join(breaks, "; ")}
	}
	err := r.judgesSomething(ctx, u, carried{ca: c.ca, store: c.store, tests: tests}, ws, prof)
	var holds *holds
	switch {
	case errors.As(err, &holds):
		r.say(4, u.id, "%s: its tests pass on the estate as it stood: what they judge holds already", u.id)
		return harness.Held{Already: true}
	case err != nil:
		return harness.Held{Why: err.Error()}
	}
	r.mu.Lock()
	r.ledger = append(slices.DeleteFunc(r.ledger, func(t meta.TestRecord) bool { return t.Unit == u.id }), tests...)
	r.mu.Unlock()
	v, err := r.reviewTests(ctx, u, ws, 4)
	if err != nil {
		r.say(4, u.id, "%s: its tests could not be reviewed as they were written (%v): assurance reads them with the code", u.id, err)
		return harness.Held{Stand: true}
	}
	if !v.sufficient() {
		r.mu.Lock()
		if r.heldRounds == nil {
			r.heldRounds = map[string]int{}
		}
		r.heldRounds[u.id]++
		n := r.heldRounds[u.id]
		r.mu.Unlock()
		if n <= r.cfg.reviewRounds() {
			return harness.Held{Why: v.forAuthor()}
		}
		r.say(4, u.id, "%s: its tests were found wrong %d times as they were written: assurance reads them again with the code", u.id, n)
		return harness.Held{Stand: true}
	}
	files := map[string][]byte{}
	for _, t := range tests {
		if b, err := os.ReadFile(filepath.Join(ws, filepath.FromSlash(t.File))); err == nil {
			files[t.File] = b
		}
	}
	r.mu.Lock()
	if r.held == nil {
		r.held = map[string]heldTests{}
	}
	r.held[u.id] = heldTests{review: v, files: files}
	r.mu.Unlock()
	r.say(4, u.id, "%s: its tests are held to their criteria as they were written, before the code", u.id)
	return harness.Held{Stand: true}
}

// heldAsTheyAre is whether a unit's tests were held and stand in ws as
// they were then.
func (r *Run) heldAsTheyAre(unit, ws string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	h, ok := r.held[unit]
	if !ok {
		return false
	}
	for f, was := range h.files {
		if now, err := os.ReadFile(filepath.Join(ws, filepath.FromSlash(f))); err != nil || !bytes.Equal(now, was) {
			return false
		}
	}
	return true
}

// stillHeld lets go of a unit's held tests where its agent changed them
// after they were held: assurance then reads them as they are.
func (r *Run) stillHeld(unit, ws string) {
	if !r.heldAsTheyAre(unit, ws) {
		r.mu.Lock()
		delete(r.held, unit)
		r.mu.Unlock()
	}
}
