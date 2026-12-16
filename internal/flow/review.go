package flow

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/igannytskyi/iflow/internal/agent/llm"
	"github.com/igannytskyi/iflow/internal/method/artifact"
)

// Reviewing is a consumer refusing at a boundary before a person is asked:
// an agent that did not write a document reads it as the ones who will build
// from it must, and returns it to its author with what is missing. It decides
// nothing about acceptance — the criteria and the person do — and it is
// asked at most ReviewRounds times, after which what it still finds goes to
// the person beside the document.

// review is what a reviewing agent answers.
type review struct {
	Verdict   string    `json:"verdict"`
	Findings  []finding `json:"findings"`
	Questions []string  `json:"questions_for_the_person"`
}

type finding struct {
	Severity   string `json:"severity"`
	Where      string `json:"where"`
	Finding    string `json:"finding"`
	Suggestion string `json:"suggestion"`
}

// empty is whether a finding says nothing: no words, or only the words of
// where it is. A model held to a form fills it in so when it has nothing to
// write, and no author can mend it.
func (f finding) empty() bool {
	said := strings.TrimSpace(f.Finding)
	return said == "" || strings.EqualFold(said, strings.TrimSpace(f.Where))
}

// sufficient is whether nothing the reviewer found stops the work: no
// finding it called blocking. A major or minor finding is kept with the
// review and stops nothing: a document is mended only where, as written, the
// work could not be done or judged, or would be built wrong.
func (v review) sufficient() bool {
	for _, f := range v.Findings {
		if f.Severity == "blocking" {
			return false
		}
	}
	return true
}

// blocking is the review as its author is handed it to mend: the findings
// that stop the work, and nothing else.
func (v review) blocking() string {
	var b strings.Builder
	for _, f := range v.Findings {
		if f.Severity != "blocking" {
			continue
		}
		fmt.Fprintf(&b, "- %s: %s", f.Where, f.Finding)
		if f.Suggestion != "" {
			b.WriteString(" — " + f.Suggestion)
		}
		b.WriteString("\n")
	}
	return b.String()
}

// forAuthor is the review as the author is handed it.
func (v review) forAuthor() string {
	var b strings.Builder
	for _, f := range v.Findings {
		fmt.Fprintf(&b, "- [%s] %s: %s", f.Severity, f.Where, f.Finding)
		if f.Suggestion != "" {
			b.WriteString(" — " + f.Suggestion)
		}
		b.WriteString("\n")
	}
	for _, q := range v.Questions {
		b.WriteString("- [question for the person] " + q + "\n")
	}
	return b.String()
}

// markdown is the review as it is kept beside the change.
func (v review) markdown(title, by string) string {
	var rows [][]string
	for _, f := range v.Findings {
		rows = append(rows, []string{f.Severity, f.Where, f.Finding, f.Suggestion})
	}
	var b strings.Builder
	b.WriteString("# " + title + "\n\n")
	verdict := "sufficient: nothing found stops the work"
	if !v.sufficient() {
		verdict = "insufficient: what is marked blocking is mended where it stands; the rest stops nothing"
	}
	b.WriteString("Reviewed by " + by + ". Verdict: " + verdict + ".\n\n## Findings\n\n")
	if len(rows) == 0 {
		b.WriteString("None.\n")
	} else {
		b.WriteString("| Severity | Where | Finding | Suggestion |\n|---|---|---|---|\n")
		for _, r := range rows {
			for i := range r {
				r[i] = strings.ReplaceAll(strings.ReplaceAll(r[i], "|", `\|`), "\n", " ")
			}
			b.WriteString("| " + strings.Join(r, " | ") + " |\n")
		}
	}
	b.WriteString("\n## Questions only the person can answer\n\n")
	if len(v.Questions) == 0 {
		b.WriteString("None.\n")
	}
	for _, q := range v.Questions {
		b.WriteString("- " + q + "\n")
	}
	return b.String()
}

const reviewForm = `Answer with one JSON object and nothing else:
{"verdict": "sufficient" or "insufficient",
 "findings": [{"severity": "blocking" | "major" | "minor", "where": the section or unit, "finding": what is wrong or missing, "suggestion": how to resolve it}],
 "questions_for_the_person": [what only the person who asked for the change can decide — never guess an answer to these]}
Blocking: as written, the work cannot be done or judged, or it would be built wrong — and only that. Major: worth fixing, but the work can go on as it is. Minor: worth improving. Only a blocking finding stops the work, and its author then mends exactly the places you name; anything else is kept beside the document and stops nothing.
A document fit to build from is the usual case: then the verdict is "sufficient" and there is no blocking finding. Do not look for something to say: a finding is a defect you can point to in the text, never a preference, a wish for more detail, or a test you would have written too. Be specific; do not praise; do not repeat the document.`

// recordFrame is how the framework's own part of a specification's record
// reads, told to its reviewer so that what the framework always writes is
// never taken for the author's contradiction.
const recordFrame = `How the record reads — the framework writes this part, and it is never a finding:
- Scope: Included are the files the code may change. Excluded are the new tests and the estate's suite, which the code may not touch. The new tests are written with the code, by the units that write it; they do not exist yet, and the arbiters name them. A new test that is excluded and arbitrates a criterion is the case, not a contradiction.

`

// criteriaChecks is what a reviewer of either form holds each criterion
// to: what makes it a test can be written for, and judged, without guessing.
const criteriaChecks = `- Does each criterion judge one behaviour — one fact in "then", not a list? One that packs several is blocking: name how it splits.
- Does each criterion a new test judges say what the test calls ("through") and give one case with its values ("example")? One without either is blocking.
- Does a criterion need for real what a test cannot have — a remote service such as GitHub, the network, a model, a tool the test machine may lack, history the copy does not hold — and not list it in "stand_ins"? That is blocking: a test cannot reach it, and a stand-in for what is not listed is refused.
- The criterion that nothing else in the estate moves is the framework's, added to every change: never ask for it, nor find it missing.
`

// specReviewSystem is how a short specification is reviewed — the design
// is the plan's, and is never asked of it — and specReviewSystemFull how a
// full one is.
const (
	specReviewSystem = `You review a specification before anyone builds from it. You did not write it. The agents who will build it each see only their own part and never talk to anyone, so the document must stand alone.

Judge it as they will need it:
- Is every way a person uses it described, with its edge cases (wrong input, repetition, expiry, absence, refusal, concurrency)?
- Is every requirement judged by some criterion, and does every criterion judge something a person can observe, at the estate's own entry point?
- Does at least one criterion judge the behaviour where it is really reached — a key or a click in the window, a command, a route — and not only a part working alone? A wiring nothing judges is where a change that passes its tests still does nothing; its absence is a major finding, blocking only where nothing at all would show the change works.
- Is it short? The specification states what changes and how it is judged; the design — data, interfaces, files, tests — is the plan's, written by a planner who reads the code. Never ask for design, for more detail, or for sections it leaves out: a specification that says what to build and how to judge it is fit to build from.
- Is a criterion left to the person's reading ("procedure": "human") that a test could judge — a figure, a sum, a count, a value, what a command prints? That is blocking: what code computes is judged by tests; only how something looks or reads to a person is the person's.
- Does it fit the estate as its names show, without inventing what is there or missing what must change?
- Is anything contradictory, vague, or left to taste that should be decided?
` + criteriaChecks + `
` + recordFrame + reviewForm
	specReviewSystemFull = `You review a specification before anyone builds from it. You did not write it. The agents who will build it each see only their own part and never talk to anyone, so the document must stand alone.

Judge it as they will need it:
- Is every way a person uses it described, with its edge cases (wrong input, repetition, expiry, absence, refusal, concurrency)?
- Is every requirement judged by some criterion, and does every criterion judge something a person can observe, at the estate's own entry point?
- Does at least one test go through the way the behaviour is really reached — the window's input router for a key or a click, the command line for a command, the HTTP handler for a route — and not only call an inner function by hand? A wiring nobody exercises is where a change that passes its tests still does nothing; its absence is a major finding, blocking only where nothing at all would show the change works.
- Is the design concrete enough to build without guessing: data kept, interfaces with their methods, routes or commands, which file holds what, what tests stand in for?
- Is a criterion left to the person's reading ("procedure": "human") that a test could judge — a figure, a sum, a count, a value, what a command prints? That is blocking: what code computes is judged by tests; only how something looks or reads to a person is the person's.
- Does it fit the estate as its names show, without inventing what is there or missing what must change?
- Is anything contradictory, vague, or left to taste that should be decided?
` + criteriaChecks + `
` + recordFrame + reviewForm
)

const planReviewSystem = `You review a plan that divides a specified change into units of work, before agents carry it out. You did not write it. Each unit's agent sees only its own brief, the files it may change and the code around them — never the specification or the other briefs.

Judge each unit as its agent will need it:
- Could it be carried out from its brief alone, without guessing names, signatures or behaviour?
- Is every requirement and criterion of the specification served by some unit, and nothing done twice or by no one?
- Does any unit rely on a helper, a method or an ability that is neither in what exists — the definitions you are given — nor provided by an earlier unit? A test that needs machinery the estate does not have, assumed to be there, is blocking: name what is missing.
- Is the order right: does each unit have what it relies on from the units before it, and leave the estate building? A unit that uses what another unit writes must come after it; two units defining the same name is blocking.
- Is any unit too large for one agent in one answer, or split where it should not be?

The plan is held to rules the framework checks, and a finding never asks it to break one: every unit writes the tests that judge what it serves and the code that passes them, and is done when they and the suite pass; a unit writes only files of the specification's scope and its new test files; units that share a file run in the plan's order.

` + reviewForm

// reviewed asks a reviewing agent, m, about a document and keeps what it
// said beside the change.
func (r *Run) reviewed(ctx context.Context, m llm.Model, area int, kind, system, prompt string, round int) (review, error) {
	r.say(area, "", "asking %s to review the %s, round %d", m.Name(), kind, round)
	began := time.Now()
	var v review
	kept, handed := r.handed("reviewer of the "+kind, system, prompt)
	// A review with an empty finding is no review: it is asked for once
	// more, and what is empty then stops nothing.
	for again := false; ; again = true {
		v = review{}
		_, u, err := llm.AskJSON(llm.Within(ctx, "reviewer of the "+kind), m, system, prompt, &v)
		r.spend(u)
		r.cost(artifact.Cost{Area: area, What: fmt.Sprintf("review of the %s, round %d", kind, round), Actor: m.Name(), Turns: 1,
			Handed: handed, Kept: kept}, u, time.Since(began))
		if err != nil {
			return v, err
		}
		if !slices.ContainsFunc(v.Findings, finding.empty) {
			break
		}
		if again {
			v.Findings = slices.DeleteFunc(v.Findings, finding.empty)
			r.say(area, "", "the reviewer again named a finding and said nothing of it: it is left out")
			break
		}
		r.say(area, "", "the reviewer named a finding and said nothing of it: asked again")
		began = time.Now()
	}
	dir := filepath.Join(r.dir, "reviews")
	if err := os.MkdirAll(dir, 0o755); err == nil {
		// Numbered across every round the document went through, so that a
		// review after the person sent it back does not replace one before.
		base := strings.ReplaceAll(kind, " ", "-")
		kept, _ := filepath.Glob(filepath.Join(dir, base+"-*.md"))
		name := fmt.Sprintf("%s-%d.md", base, len(kept)+1)
		_ = os.WriteFile(filepath.Join(dir, name), []byte(v.markdown(fmt.Sprintf("Review of the %s, round %d", kind, round), m.Name())), 0o644)
	}
	n := 0
	for _, f := range v.Findings {
		if f.Severity == "blocking" { // what sufficient counts, and nothing else
			n++
		}
	}
	r.say(area, "", "the reviewer found %d finding(s), %d of them stopping the work, and %d question(s) for you", len(v.Findings), n, len(v.Questions))
	_ = r.record("review", r.id("SPEC"), fmt.Sprintf("the %s reviewed, round %d: %d finding(s), %d stopping the work", kind, round, len(v.Findings), n))
	return v, nil
}
