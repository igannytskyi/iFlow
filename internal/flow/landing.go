package flow

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/igannytskyi/iflow/internal/agent/harness"
	"github.com/igannytskyi/iflow/internal/agent/llm"
	"github.com/igannytskyi/iflow/internal/github"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/method/gate"
	"github.com/igannytskyi/iflow/internal/method/meta"
)

// arbitrate runs the framework's own tests against it as it is now, where
// the change landed on the framework itself and nothing has run them since
// it last changed: R22 holds such a landing until they pass, and running
// them is the framework's work, not the person's.
func (r *Run) arbitrate(ctx context.Context, home string) {
	// home is the framework the change landed in, wherever its copy is: the
	// one at work here, its worktree, or another the bench laid out.
	if !gate.IsFramework(home) {
		return
	}
	if _, ok := gate.Verified(home)[gate.ArbitersKey(home)]; ok {
		return
	}
	r.say(6, r.id("SPEC"), "the framework changed, so its own tests are run against it as it is now (R22)")
	began := time.Now()
	run, err := gate.Arbiters(ctx, home, r.cfg.Bounds.Agent.Filled().SuiteTime.D())
	r.cost(artifact.Cost{Area: 6, What: "the framework's own tests, run against it as it is now", Actor: "the framework's arbiters"}, llm.Usage{}, time.Since(began))
	switch {
	case err != nil:
		r.say(6, r.id("SPEC"), "the framework's tests could not be run: %v", err)
	case !run.Passed:
		r.say(6, r.id("SPEC"), "the framework's own tests fail against it as it is now")
	}
}

// landed is area 6, the intent's worktree removed once the change landed.
func (r *Run) landed(ctx context.Context) error {
	if r.tree == nil {
		r.openTree(ctx) // resumed past area 4: the worktree it left
	}
	err := r.land(ctx)
	if err == nil {
		r.closeTree(ctx)
	}
	return err
}

// land is area 6: each accepted candidate entered into the estate, in the
// order the plan gave, while its evidence still holds.
func (r *Run) land(ctx context.Context) error {
	r.set(6, Working)
	doc := meta.Landing{Schema: meta.SchemaVersion, Name: r.slug}
	// One change at a time enters the estate.
	release, err := r.hold(ctx, 6)
	if err != nil {
		return r.fail(6, "the estate could not be held for the landing: %v", err)
	}
	defer release()
	published := r.published(ctx)
	if published {
		// What was merged on origin since the change began is ground it
		// lands on too: brought up first, the estate holds it, and the
		// change is merged with it below as with anything else that moved.
		r.syncLocked(ctx, 6)
	}
	// The estate may have moved since admission: another change landed on
	// the same ground. Entering whole files now would undo it, and the
	// evidence was gathered against ground that is no longer there. Where
	// the two changes' edits are apart, they are merged and the whole suite
	// is run on the estate as it is now with the change on it; where they
	// overlap, or the suite fails, the change stops.
	merged, moved, why := r.rebased(ctx)
	if why != "" {
		_ = r.record("landing", r.id("SPEC"), "stopped: the estate moved under it — "+why)
		return r.fail(6, "the estate moved since this change was admitted (%s), and it cannot be laid on the estate as it is now: %s. Carry it again from the estate as it is now", strings.Join(moved, "; "), why)
	}
	if len(merged) > 0 {
		r.say(6, r.id("SPEC"), "the estate moved under it (%s); merged with what moved it, the whole suite passes on the estate as it is now", strings.Join(moved, "; "))
		_ = r.record("landing", r.id("SPEC"), "merged onto the estate as it is now: "+strings.Join(moved, "; ")+"; the whole suite passed on the merged ground")
	}
	// Where what lands is offered for review and the intent has a worktree,
	// it enters there, on the estate as it is now, and is committed on its
	// branch: the estate's checkout is not touched. Elsewhere it enters the
	// estate itself.
	ground := r.repo
	if published && r.tree != nil {
		if err := r.onEstate(ctx); err != nil {
			return r.fail(6, "the change could not be laid in its worktree on the estate as it is now: %v", err)
		}
		ground = r.tree.Dir
	}
	var entered []string
	for i, u := range r.units {
		files, err := harness.Overlay(r.cands[u.id], ground)
		if err != nil {
			return r.fail(6, "%s could not be entered: %v", u.id, err)
		}
		entered = append(entered, files...)
		for rel, b := range merged {
			if inScope(rel, u.scope) || slices.Contains(r.codeScope(), rel) {
				if err := os.WriteFile(filepath.Join(ground, filepath.FromSlash(rel)), b, 0o644); err != nil {
					return r.fail(6, "%s could not be entered merged: %v", rel, err)
				}
				entered = append(entered, rel)
			}
		}
		doc.Entries = append(doc.Entries, meta.Entry{Order: i + 1, Unit: u.id, VerdictState: "settled",
			StillValid: "yes", EnteredAt: today(), Invalidated: "nothing the evidence relies on"})
		r.say(6, u.id, "%s entered", u.id)
	}
	// What entered is committed at once, whatever the checks below find,
	// on the change's own branch: the checks run on it there, and the
	// estate is put back on its branch once the landing is done. That
	// branch moves only when the change is merged into it, so a change
	// refused or closed leaves it as it was, under every run after it.
	var commit, was string
	if published {
		commit, was = r.commit(ctx, ground, doc, entered)
		doc.Commit = commit
		switch {
		case ground != r.repo:
			was = "" // the estate's own branch, which the offer finds
		case was != "":
			defer r.putBack(ctx, was)
		}
	}
	if err := artifact.Save(r.dir, artifact.Landing, doc); err != nil {
		return r.fail(6, "the landing could not be written: %v", err)
	}
	for _, u := range r.units {
		if err := r.record("landing", u.id, "entered"); err != nil {
			return err
		}
	}
	c, err := artifact.Load(r.dir)
	if err == nil {
		c.Root = ground // the claims are repeated where the change entered
		began := time.Now()
		var kept func(string) (string, bool)
		if !r.cfg.RepeatTwice {
			kept = func(ev string) (string, bool) {
				// The report a run wrote, where it wrote one: compared test
				// by test. What it said, where not.
				if b, err := os.ReadFile(filepath.Join(r.dir, "evidence", ev+".report")); err == nil {
					return string(b), true
				}
				b, err := os.ReadFile(filepath.Join(r.dir, "evidence", ev+".txt"))
				return string(b), err == nil
			}
		}
		reps, err := r.cfg.Gate.RepeatAgainst(ctx, c, kept)
		r.cost(artifact.Cost{Area: 6, What: "every claim to repeat, run twice", Actor: "the gate"}, llm.Usage{}, time.Since(began))
		if err == nil {
			for _, rp := range reps {
				if rp.Same {
					r.say(6, rp.Evidence, "%s repeated: %s gave the same result twice", rp.Evidence, rp.Shown())
				} else {
					r.fail(6, "%s repeated: %s did not give the same result twice — %s", rp.Evidence, rp.Shown(), rp.Differs)
				}
				// The framework's whole suite, repeated here on the landed
				// framework and passing, is the arbiters' run: R22 is told
				// so, and it is not run a third time on the same content.
				if rp.Same && rp.Passed && gate.IsArbiterRun(rp.Command) && gate.IsFramework(ground) {
					_ = gate.NoteVerified(ground, gate.ArbitersKey(ground), "every arbiter passed against this framework, run as "+rp.Evidence+"'s repeat")
				}
			}
		}
	}
	r.arbitrate(ctx, ground)
	if rep, err := r.check(ctx, 6); err != nil || !rep.Passed() {
		return r.fail(6, "the landing does not pass the gate")
	}
	if commit != "" {
		_ = r.offer(ctx, doc, commit, was) // said and recorded; the landing stands
	}
	r.set(6, Done)
	return nil
}

// described is what a commit of the change and its pull request say, in
// English as everything iFlow writes to git is: the first sentence of the
// change as its specification states it, and the whole of that with how
// it entered. The person's own words stay in the change's record; where
// the specification states nothing, the change's slug is the title.
func (r *Run) described(doc meta.Landing) (title, body string) {
	var units []string
	for _, e := range doc.Entries {
		units = append(units, e.Unit)
	}
	var spec meta.Specification
	_, _ = artifact.LoadJSON(r.dir, artifact.Specification, &spec)
	stated := strings.Join(strings.Fields(spec.Prose), " ")
	title = r.slug
	if first := firstSentence(stated); first != "" {
		title = first
	}
	body = "Carried through iFlow as " + r.slug + ": " + strings.Join(units, ", ") + " entered, each on evidence its gate accepted. " +
		"The change's record is changes/" + r.slug + " where the service keeps the project."
	if stated != "" {
		body = stated + "\n\n" + body
	}
	return title, body
}

// firstSentence is s up to the end of its first sentence: a full stop,
// a question or an exclamation mark followed by a space, or the end.
func firstSentence(s string) string {
	for i := 0; i+1 < len(s); i++ {
		if strings.ContainsRune(".?!", rune(s[i])) && s[i+1] == ' ' {
			return s[:i+1]
		}
	}
	return s
}

// commit commits what the landing entered in ground on the change's own
// branch, started where ground is, and leaves ground on it; it answers
// with the commit and the branch ground was on. The commit is "" where
// it could not be made, which is said and recorded.
func (r *Run) commit(ctx context.Context, ground string, doc meta.Landing, entered []string) (commit, was string) {
	slices.Sort(entered)
	entered = slices.Compact(entered)
	title, body := r.described(doc)
	c, was, err := r.cfg.GitHub.Commit(ctx, ground, r.branch(), title, body, entered)
	if err != nil {
		r.say(6, r.id("SPEC"), "what entered could not be committed: %v", err)
		_ = r.record("landing", r.id("SPEC"), "not committed: "+err.Error())
		return "", was
	}
	return c, was
}

// putBack puts the estate back on the branch it was on before the landing
// committed on the change's own; where it cannot be, that is said, as the
// next change would otherwise start on this one.
func (r *Run) putBack(ctx context.Context, was string) {
	if err := r.cfg.GitHub.Switch(context.WithoutCancel(ctx), r.repo, was); err != nil {
		r.say(6, r.id("SPEC"), "the estate is left on %s: %v", r.branch(), err)
		_ = r.record("landing", r.id("SPEC"), "the estate is left on "+r.branch()+": "+err.Error())
	}
}

// branch is the change's own branch, which its landing is committed on and
// its pull request is of.
func (r *Run) branch() string { return "iflow/" + r.slug }

// offer offers the landing's commit for review as a pull request of its
// own, and writes the pull request's address into the landing. What entered
// stays entered whether or not it can be offered: a failure here is said
// and recorded, and the landing stands; the error says it for a run that
// does nothing but offer it again. The pull request is into base: the
// branch the estate is on, where "".
func (r *Run) offer(ctx context.Context, doc meta.Landing, commit, base string) error {
	title, body := r.described(doc)
	began := time.Now()
	o, err := r.cfg.GitHub.Offer(ctx, github.Change{Repo: r.repo, Commit: commit, Branch: r.branch(), Base: base, Title: title, Body: body})
	r.cost(artifact.Cost{Area: 6, What: "what entered, offered as a pull request", Actor: "git"}, llm.Usage{}, time.Since(began))
	if err != nil {
		r.say(6, r.id("SPEC"), "what entered could not be offered as a pull request: %v", err)
		_ = r.record("landing", r.id("SPEC"), "not offered for review: "+err.Error())
		return fmt.Errorf("what entered could not be offered for review: %w", err)
	}
	doc.PullRequest = o.URL
	if err := artifact.Save(r.dir, artifact.Landing, doc); err != nil {
		r.say(6, r.id("SPEC"), "offered as %s, but the landing could not say so: %v", o.URL, err)
		return fmt.Errorf("offered as %s, but the landing could not say so: %w", o.URL, err)
	}
	note := "offered for review as " + o.URL
	switch {
	case o.First:
		note = "pushed as the first of " + o.URL + ": origin held no such branch yet, so there was nothing to review it against"
	case o.Stacked:
		note += ", on what landed before it and is not merged yet: it could not be laid on origin's branch alone"
	}
	_ = r.record("landing", r.id("SPEC"), note)
	r.say(6, r.id("SPEC"), "%s", note)
	return nil
}
