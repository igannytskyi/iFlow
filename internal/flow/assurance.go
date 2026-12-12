package flow

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/igannytskyi/iflow/internal/agent/harness"
	"github.com/igannytskyi/iflow/internal/agent/llm"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/method/meta"
)

// refused is a finished change the person read and did not affirm: its
// units are carried again with what the person said.
// refused is a finished change not affirmed: by the person, where by is
// empty, or by the reviewer of the tests a change unit wrote with its code.
type refused struct{ why, by string }

func (e *refused) Error() string {
	if e.by != "" {
		return e.by + " found the tests wrong: " + e.why
	}
	return "the person did not affirm the change: " + e.why
}

// assure is area 5: evidence gathered in a copy of the estate holding every
// candidate, by what judges the change, and a verdict on every criterion.
func (r *Run) assure(ctx context.Context) error {
	r.set(5, Working)
	prof, ok := detect(r.repo)
	if !ok {
		return r.fail(5, "nothing here says how this estate's tests are run, so no evidence can be gathered: every criterion would be undecided")
	}
	var overlays []string
	for _, u := range r.units {
		overlays = append(overlays, r.cands[u.id])
	}
	ws, err := harness.Snapshot(r.repo, overlays...)
	if err != nil {
		return r.fail(5, "a workspace could not be made: %v", err)
	}
	defer os.RemoveAll(ws)
	// The estate may have moved since the candidates were made: another
	// change landed on the same files. The evidence is gathered on the
	// ground the change would land on — its edits merged with what moved
	// them, as the landing does — and not on whole files that undo the other.
	merged, moved, conflicts := r.drift()
	if len(conflicts) > 0 {
		return r.fail(5, "the estate moved since this change was executed (%s), and it cannot be laid on the estate as it is now: %s. Carry it again from the estate as it is now", strings.Join(moved, "; "), strings.Join(conflicts, "; "))
	}
	for rel, b := range merged {
		if err := os.WriteFile(filepath.Join(ws, filepath.FromSlash(rel)), b, 0o644); err != nil {
			return r.fail(5, "the merged %s could not be written: %v", rel, err)
		}
	}
	if len(merged) > 0 {
		r.say(5, r.id("SPEC"), "the estate moved under it (%s): judged merged with what moved it", strings.Join(moved, "; "))
	}
	// The evidence is gathered where it is repeated at landing: in a
	// repository of the estate's history, as the estate is.
	if err := harness.Versioned(ctx, r.repo, ws); err != nil {
		return r.fail(5, "the workspace could not be given the estate's history: %v", err)
	}
	doc := meta.Assurance{Schema: meta.SchemaVersion, Name: r.slug}
	passed := map[string]bool{} // evidence id → passed
	byCriterion := map[string]string{}
	// critHolds is, for each criterion the ledger has tests of, whether
	// every one of them passed, as the runner's report says: one failing
	// test fails its own criterion, and no other.
	critHolds := map[string]bool{}
	var testsWrong string // what the reviewer of a change unit's tests found
	for i, prep := range r.units {
		if len(r.ledgerOf(prep.id)) == 0 {
			continue // it wrote no test: what it serves the existing tests or the person decide
		}
		ca := r.id("CA", i+1)
		names := r.ledgerTests(prep.id)
		cmd := prof.Only(names)
		run := runTests(ctx, ws, prof, names)
		ok, out, took := len(run.failed(names)) == 0, run.Out, run.Took
		if !ok {
			r.failing(run.said())
		}
		ev := r.id("EV", i+1, 1)
		r.cost(artifact.Cost{Area: 5, Unit: prep.id, What: ev + ": the change's tests", Actor: prof.Name}, llm.Usage{}, took)
		passed[ev] = ok
		r.keepOutput(ev, out)
		if run.Reported && run.Cmd != nil && len(run.Results) > 0 {
			// The claim is the command that ran, and its result is the
			// report it wrote: what a repeat runs again, and compares test
			// by test, not word by word.
			cmd = run.Cmd
			r.keepReport(ev, run.Raw)
		}
		// Written by the agent that wrote the code, they stand apart from it
		// only once someone who wrote neither holds them to the criteria:
		// without that, they support no verdict (R3).
		independence, sound := meta.ByExecutor, true
		how := "written by " + prep.id + " with the code, and failed against the estate as it stood without it — candidates/" + ca + "/failing-before.txt"
		v, err := review{}, error(nil)
		r.mu.Lock()
		h, held := r.held[prep.id]
		r.mu.Unlock()
		if held {
			v = h.review
			how += "; held to the criteria as they were written, before the code"
		} else {
			v, err = r.reviewTests(ctx, prep, ws, 5)
		}
		switch {
		case err != nil:
			independence, sound = meta.NotIndependent, false
			how += "; held to the criteria by nobody who did not write them: the reviewer could not be had (" + err.Error() + ")"
		case !v.sufficient() && r.refusals >= r.cfg.Bounds.Flow.Filled().Refusals:
			// Mended as often as a change is carried again, and passing: the
			// person, who wrote neither them nor the code, settles whether
			// they judge the criteria — the reviewer's word is not the last.
			got, err := r.ask(ctx, 5, "The tests "+prep.id+" wrote pass, but "+testsReviewer+", after "+fmt.Sprint(r.refusals)+" rounds of mending, still finds them not judging the criteria:\n\n"+v.blocking()+
				"\n\nAccept them as judging the criteria, and the change goes on to land, or send it back saying why, and it stops.")
			if err != nil {
				return err
			}
			if got.ok {
				how += "; " + testsReviewer + " found them wrong, and " + r.who(got) + ", who wrote neither them nor the code, held them to judge the criteria over it"
				r.say(5, ev, "%s: %s held the tests to judge the criteria, over %s", ev, r.who(got), testsReviewer)
				break
			}
			independence, sound = meta.NotIndependent, false
			how += "; " + testsReviewer + " found them wrong, and " + r.cfg.Person + " agreed: " + got.ground
			testsWrong = v.blocking() + "\n" + r.cfg.Person + ": " + got.ground
		case !v.sufficient():
			independence, sound = meta.NotIndependent, false
			how += "; " + testsReviewer + " found them wrong"
			testsWrong = v.blocking()
		default:
			how += "; held to the criteria by " + testsReviewer + " who found nothing that stops them"
		}
		if !run.Reported {
			how += "; " + run.Why
		}
		doc.Evidence = append(doc.Evidence, meta.Evidence{ID: ev, Subject: meta.OfCandidate, Kind: meta.TestRun, Producer: shown(cmd),
			Independence: independence, How: how,
			Repeatable: meta.Yes, ObtainedAt: today(), ValidUntil: "next change to " + strings.Join(r.spec.Scope, ", ")})
		failed := run.failed(names)
		for _, t := range r.ledgerOf(prep.id) {
			byCriterion[t.Criterion] = ev
			holds, seen := critHolds[t.Criterion]
			critHolds[t.Criterion] = sound && (holds || !seen) && !slices.Contains(failed, t.Test)
		}
		r.say(5, ev, "%s: %s %s", ev, shown(cmd), verdictWord(ok))
	}
	whole := runSuite(ctx, ws, prof, r.cfg.Bounds.Agent.Filled().SuiteTime.D())
	ok2, out, took := whole.Passed, whole.Out, whole.Took
	// What the whole change is judged on is numbered after the last unit's
	// own tests, never as them: one id, one run, or a repeat of the suite
	// is set against the unit's report.
	suite := r.id("EV", len(r.units), 2)
	r.cost(artifact.Cost{Area: 5, What: suite + ": the whole suite", Actor: prof.Name}, llm.Usage{}, took)
	passed[suite] = ok2
	r.keepOutput(suite, out)
	if whole.Reported && len(whole.Results) > 0 {
		r.keepReport(suite, whole.Raw)
	}
	doc.Evidence = append(doc.Evidence, meta.Evidence{ID: suite, Subject: meta.OfCandidate, Kind: meta.TestRun, Producer: shown(whole.Cmd),
		Independence: meta.ByExecutor, How: "the estate's own suite, written before this change and outside everything it touched",
		Repeatable: meta.Yes, ObtainedAt: today(), ValidUntil: "next change to the estate"})
	r.say(5, suite, "%s: %s %s", suite, shown(whole.Cmd), verdictWord(ok2))
	// A suite that failed only on tests of the estate's own, which pass run
	// again alone, failed on the estate's flakiness, not on the change.
	var flaky []string
	if !ok2 {
		flaky = r.flakyIn(ctx, ws, prof, whole)
	}
	// What only a person can see, the person affirms, reading the finished
	// change before it lands: one question, every such criterion in it.
	var byPerson []string
	for i, c := range r.spec.Criteria {
		if c.Procedure == "human" {
			id := r.id("CR", i+1)
			byPerson = append(byPerson, fmt.Sprintf("%s: when %s, then %s", id, c.When, c.Then))
			byCriterion[id] = r.id("EV", len(r.units), 3)
		}
	}
	var refusal string
	if len(byPerson) > 0 {
		ev := r.id("EV", len(r.units), 3)
		question := "Does the change do what only you can judge? Read the whole change — All files changed — and accept if each of these holds, or send it back saying which does not:\n\n" + strings.Join(byPerson, "\n")
		if w := r.widenedSaid(); w != "" {
			question += "\n\nWhere the plan's division was found wrong, units changed beyond it, within the specification's scope:\n\n" + w
		}
		got, err := r.ask(ctx, 5, question)
		if err != nil {
			return err
		}
		passed[ev] = got.ok
		how := "affirmed by " + r.who(got) + ", who did not write the candidate, reading it before it landed"
		if !got.ok {
			how = "refused by " + r.cfg.Person + ": " + got.ground
		}
		doc.Evidence = append(doc.Evidence, meta.Evidence{ID: ev, Subject: meta.OfCandidate, Kind: meta.HumanAffirmation,
			Producer: r.cfg.Person, Independence: meta.ByExecutor, How: how, Repeatable: meta.No, ObtainedAt: today()})
		r.say(5, ev, "%s: %s %s", ev, r.who(got), map[bool]string{true: "affirmed it", false: "did not affirm it: " + got.ground}[got.ok])
		if !got.ok {
			refusal = got.ground
		}
	}
	n := 0
	allMet := true
	judgedByNew := map[string]bool{}
	for i, c := range r.spec.Criteria {
		if c.New && c.Procedure != "human" {
			judgedByNew[r.id("CR", i+1)] = true
		}
	}
	for _, u := range r.units {
		for _, c := range u.criteria {
			ev, ok := byCriterion[c]
			if !ok {
				ev = suite
			}
			n++
			outcome, why := verdictOn(c, critHolds, passed[ev], judgedByNew[c])
			if outcome != meta.Met {
				allMet = false
			}
			if why != "" {
				r.say(5, c, "%s", why)
			}
			ve := r.id("VE", n)
			doc.Verdicts = append(doc.Verdicts, meta.Verdict{ID: ve, Unit: u.id, Criterion: c, Outcome: outcome, Evidence: []string{ev}, State: meta.Settled})
			r.say(5, ve, "%s: %s on %s — %s, on %s", ve, u.id, c, outcome, ev)
		}
	}
	if allMet {
		for _, ref := range r.settles {
			doc.Settled = append(doc.Settled, meta.Settlement{Escalation: ref, ResolvedBy: "this change", Note: "every criterion met; started to close it"})
			r.say(5, ref, "%s is closed by this change", ref)
		}
	}
	if err := artifact.Save(r.dir, artifact.Assurance, doc); err != nil {
		return r.fail(5, "the assurance could not be written: %v", err)
	}
	for _, v := range doc.Verdicts {
		if err := r.record("assurance", v.ID, string(v.Outcome)); err != nil {
			return err
		}
	}
	if rep, err := r.check(ctx, 5); err != nil || !rep.Passed() {
		return r.fail(5, "the assurance does not pass the gate")
	}
	if !allMet && testsWrong != "" && r.refusals < r.cfg.Bounds.Flow.Filled().Refusals {
		return &refused{why: testsWrong, by: testsReviewer}
	}
	if !allMet && refusal != "" && r.refusals < r.cfg.Bounds.Flow.Filled().Refusals {
		return &refused{why: refusal}
	}
	switch {
	case !allMet && testsWrong != "":
		// Not a test that failed: the tests, mended as often as a change is
		// carried again, still do not judge what the criteria say.
		return r.fail(5, "the tests pass, but %s still finds them not judging the criteria after %d rounds of mending, so nothing enters: %s", testsReviewer, r.refusals, testsWrong)
	case !allMet && refusal != "":
		return r.fail(5, "%s did not affirm the change after %d rounds of mending, so nothing enters: %s", r.cfg.Person, r.refusals, refusal)
	case !allMet && len(flaky) > 0 && !slices.Contains(slices.Collect(maps.Values(critHolds)), false):
		return r.fail(5, "the estate's own %s failed in the whole suite and passed run again alone: they fail now and then, as the estate stands, whatever the change does — the estate's to mend, then the change resumed; nothing enters", strings.Join(flaky, ", "))
	case !allMet:
		return r.fail(5, "a criterion failed, so nothing enters")
	}
	r.set(5, Done)
	return nil
}

// flakyIn is the tests of the estate's own that failed in the whole suite
// and pass run again alone in ws, where every test that failed there is
// such a one; nil where any is the change's, or fails again, or the suite
// was not reported test by test.
func (r *Run) flakyIn(ctx context.Context, ws string, prof profile, whole testRun) []string {
	if !whole.Reported || whole.Unbuilt != "" {
		return nil
	}
	var own []string
	for _, u := range r.units {
		own = append(own, r.ledgerTests(u.id)...)
	}
	var names []string
	for _, n := range whole.failing() {
		top, _, _ := strings.Cut(n, "/")
		if slices.Contains(own, top) {
			return nil
		}
		if !slices.Contains(names, top) {
			names = append(names, top)
		}
	}
	if len(names) == 0 {
		return nil
	}
	if again := runTests(ctx, ws, prof, names); len(again.failed(names)) > 0 {
		return nil
	}
	return names
}

func verdictWord(ok bool) string {
	if ok {
		return "passed"
	}
	return "failed"
}

func (r *Run) keepOutput(ev, out string) {
	dir := filepath.Join(r.dir, "evidence")
	_ = os.MkdirAll(dir, 0o755)
	_ = os.WriteFile(filepath.Join(dir, ev+".txt"), []byte(out), 0o644)
}

// verdictOn is how criterion c stands: by its own tests, where the ledger
// has any — met only if every one passed; by the evidence it is judged on
// otherwise, which passed or did not; and, where new tests were to judge
// it and the ledger holds none, not met, with why.
func verdictOn(c string, critHolds map[string]bool, evidencePassed, judgedByNew bool) (meta.VerdictOutcome, string) {
	holds, tested := critHolds[c]
	switch {
	case tested && holds:
		return meta.Met, ""
	case tested:
		return meta.Failed, ""
	case judgedByNew:
		return meta.Failed, c + " was to be judged by new tests, and the test ledger holds none of it"
	case evidencePassed:
		return meta.Met, ""
	}
	return meta.Failed, ""
}

// widenedSaid is, a line a unit, the files units were given beyond their
// plan.
func (r *Run) widenedSaid() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var lines []string
	for _, u := range r.units {
		if files := r.widened[u.id]; len(files) > 0 {
			lines = append(lines, u.id+": "+strings.Join(files, ", "))
		}
	}
	return strings.Join(lines, "\n")
}

// keepReport keeps the report a run wrote for machines, beside what it said
// for people: what a repeat of its claim is compared against.
func (r *Run) keepReport(ev, raw string) {
	dir := filepath.Join(r.dir, "evidence")
	if err := os.MkdirAll(dir, 0o755); err == nil {
		_ = os.WriteFile(filepath.Join(dir, ev+".report"), []byte(raw), 0o644)
	}
}

// testsRule is what holds a test to its criterion: the reviewer judges by
// it, and the agent that writes the tests is told it before it writes them.
const testsRule = `A finding is blocking where a test:
- judges nothing its criterion states, or less than it states: it would pass on a change that does not reach the criterion's goal;
- asserts what the criterion leaves open — a helper's name, a private field, an internal order of calls, a message's exact wording the criterion does not fix — so that another correct implementation would fail it;
- was fitted to the code rather than to the criterion: it asserts what the code happens to do, where the criterion says otherwise or says nothing;
- puts a stand-in where its criterion names the real thing — the settings, a file, the records as the program writes them — or feeds data in a shape the program never writes: it then passes where the program, reading the real thing, would fail. A stand-in is sound for what the criterion lists as a test may stand in for, and for what it leaves out, such as a model or the network.

A test that judges its criterion through what a person or a caller of the estate uses, and asserts the outcome the criterion states, is sound however it is written. Style, naming and coverage beyond the criterion are not blocking.`

// testsReviewSystem is what the reviewer of a change unit's tests is told.
const testsReviewSystem = `You review the tests of a change, written by the agent that writes its code — as soon as they are written, or before the change lands. You wrote neither. Each test is said to judge one acceptance criterion; you hold each to the one it judges.

` + testsRule + `

` + reviewForm

// reviewTests has a reviewer who wrote neither hold the tests a change
// unit wrote with its code to the criteria they judge, each beside its
// criterion, the tests as they stand in ws.
func (r *Run) reviewTests(ctx context.Context, u unit, ws string, area int) (review, error) {
	var b strings.Builder
	b.WriteString("# The criteria the new tests judge\n\n")
	for i, c := range r.spec.Criteria {
		id := r.id("CR", i+1)
		if slices.Contains(r.byTests(), id) {
			fmt.Fprintf(&b, "- %s: %s — %s\n", id, c.Criterion, c.Said())
		}
	}
	b.WriteString("\n# Which test judges which criterion\n\n")
	var files []string
	for _, t := range r.ledgerOf(u.id) {
		fmt.Fprintf(&b, "- %s, in %s: %s\n", t.Test, t.File, t.Criterion)
		if !slices.Contains(files, t.File) {
			files = append(files, t.File)
		}
	}
	for _, f := range files {
		src, err := os.ReadFile(filepath.Join(ws, filepath.FromSlash(f)))
		if err != nil {
			return review{}, fmt.Errorf("%s could not be read: %v", f, err)
		}
		b.WriteString("\n# " + f + "\n\n```\n" + string(src) + "\n```\n")
	}
	return r.reviewed(ctx, r.cfg.reviewer(), area, "tests", testsReviewSystem, b.String(), 1)
}
