package flow

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/igannytskyi/iflow/internal/agent/llm"
	"github.com/igannytskyi/iflow/internal/estate"
	"github.com/igannytskyi/iflow/internal/language"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/method/meta"
)

// draftCriterion is one criterion as the author states it.
type draftCriterion struct {
	Criterion string `json:"criterion"`
	When      string `json:"when"`
	Then      string `json:"then"`
	Plan      string `json:"plan"`
	Threshold string `json:"threshold"`
	New       bool   `json:"judged_by_new_tests"`
	// Procedure is who decides it: "machine", by tests, or "human", the
	// person reading the finished change.
	Procedure string `json:"procedure"`
	// Through is what a test calls to judge it, Example one case of it
	// with its values, and StandIns what a test of it may stand in for.
	Through  string   `json:"through,omitempty"`
	Example  string   `json:"example,omitempty"`
	StandIns []string `json:"stand_ins,omitempty"`
}

// Said is the criterion as an agent or a reviewer is handed it.
func (c draftCriterion) Said() string {
	return meta.Criterion{When: c.When, Then: c.Then, Through: c.Through, Example: c.Example, StandIns: c.StandIns}.Said()
}

// suiteCriterion is the criterion every change is judged by and no author
// writes: the framework adds it, last, decided by the estate's own tests.
var suiteCriterion = draftCriterion{Criterion: "Nothing else in the estate moves.", When: "the change is made",
	Then: "every test the estate had before still passes", Plan: "not-required", Threshold: "the existing suite passes unchanged", Procedure: "machine"}

// maxCriteria is how many criteria an author writes at most: more is a
// change too large to judge well, specified in parts.
const maxCriteria = 5

// judged is every criterion the change is judged by: the author's, then
// the framework's that nothing else moves, where it is not there already.
func (d draft) judged() []draftCriterion {
	out := slices.Clone(d.Criteria)
	if !slices.ContainsFunc(out, func(c draftCriterion) bool { return c.Criterion == suiteCriterion.Criterion }) {
		out = append(out, suiteCriterion)
	}
	return out
}

// draft is what area 1 asks a model to write, before it is checked.
type draft struct {
	Slug      string `json:"slug"`
	Name      string `json:"name"`
	Statement string `json:"statement"`
	// Asked is what the person wrote, its spelling, punctuation and
	// grammar mended and nothing else: the intent as it is kept.
	Asked string `json:"asked"`
	Class string `json:"class"`
	// Route is the way the change is carried: "full", or "short" for a
	// small one (meta.ShortBreaches).
	Route string `json:"route"`
	Prose string `json:"prose"`
	// Document is the change described for a reader, as a product and a
	// design document would describe it.
	Document document `json:"document"`
	// Later are the parts of a task too large for one change: each a task
	// of its own, to be specified when this one has landed.
	Later       []string         `json:"later"`
	Criteria    []draftCriterion `json:"criteria"`
	Scope       []string         `json:"scope"`
	NewTests    []string         `json:"new_tests"`
	SuiteTests  []string         `json:"existing_tests"`
	Termination list[struct {
		Condition string `json:"condition"`
		Action    string `json:"action"`
	}] `json:"termination"`
}

// The author's instructions are one head, one form of the document, and one
// set of rules. The short form is the default: what changes and how it is
// judged, and no more — the design is the plan's. The full form, a product
// requirements document, a design document and a request for comments
// together, is kept for a run that asks for it (Config.FullSpec), as
// docs/method/specification.md describes both.
const (
	intentHead = `You state a change to software so that it can be carried out and judged without its author. You answer with one JSON object and nothing else.

`
	shortDocument = `The specification is short: what changes, and how it is judged — as little as leaves nothing to guess, and not a word more. How the code does it is the plan's, written by a planner who reads the code: never describe types, fields, functions or tests here. A person reads every word before accepting it and agents build from it; each sentence you add is one more for them to read, and one more that can contradict another. In "document", only these keys, each point one sentence:
- "summary": two to four sentences — what changes, for whom, and why.
- "flows": points — how a person uses it, one per path: the ordinary one first, then each alternative that matters.
- "requirements": points — the functional requirements, one testable statement each; numbered FR-1, FR-2… in order; as few as state the change whole.
- "edge_cases": points — only the cases this change makes possible, each with what happens.
- "non_goals": points — only what a reader would otherwise expect the change to do; often none.
- "open_questions": points — only what the person who asked must decide; never guess at these.
Leave every other key of "document" out. A task said in a sentence is a short specification: the whole document is a page at most.
"prose" is one sentence summing it up.

`
	fullDocument = `The specification you write is the whole specification of the change, as the best engineering organisations write one — a product requirements document, a design document and a request for comments together. A person reads it before accepting it; agents who never talk to that person build from it, each seeing only its part. Leave nothing to be guessed. In "document":
- "summary": one paragraph — what changes, for whom, and why, readable alone.
- "context": the problem and its motivation, and what exists now in the estate.
- "goals", "non_goals": points — what the change achieves; what could reasonably have been a goal and deliberately is not.
- "users": points — who meets the change, and in what role.
- "user_stories": points — "As a <user>, I want <action>, so that <outcome>".
- "flows": points — how a person uses it, step by step, for every path: the ordinary one and each alternative.
- "requirements": points — the functional requirements, one testable statement each; numbered FR-1, FR-2… in order.
- "non_functional": points — security, privacy, error handling, data integrity, limits, performance, accessibility, as far as they matter here.
- "architecture": points — the parts and how they talk to each other and to what exists.
- "data_model": points — what is kept, its fields and types, where and for how long.
- "interfaces": points — every route, command or function another part calls: inputs, outputs, status codes and errors, with signatures in the estate's language.
- "components": points — which file holds what.
- "technology": points — languages, libraries, protocols and services, and why, as far as the estate does not already decide them; never one the estate does not have without saying so.
- "edge_cases": points — wrong input, repetition, expiry, absence, refusal, concurrency, failure of what it depends on — each with what happens.
- "alternatives": points — designs weighed and why not chosen.
- "dependencies", "assumptions": points — what it relies on, inside the estate or out; what is taken as true without proof.
- "risks": points — what could go wrong or be misread, and how it is contained.
- "observability": points — what is logged or measured to see it work in use.
- "rollout": points — how it is shipped, migrated if anything is, and undone.
- "test_strategy": points — which tests judge which criteria, at which entry point, with which fakes.
- "success_metrics": points — how, once in use, it is known to have achieved its goals.
- "open_questions": points — only what the person who asked must decide; never guess at these, and never leave the design vague instead of asking.
"prose" is one sentence summing it up.

`
	intentRules = `Rules you must follow:
- A criterion is in the vocabulary of the intent, never of the implementation: "when these conditions hold, then this observable fact holds". It never names a file or a line, nor a function but in "through".
- A criterion judges one behaviour: "then" states one observable fact, not a list of them. Two facts are two criteria. Write at most five criteria; a task that needs more is specified in its first part, and the rest goes to "later".
- A criterion a test judges says what the test calls, and a case of it: "through" names the entry point — the command, the route, or the function of the estate's public API — as its callers name it; "example" is one case with its values, as "given the name Ada, Shout returns HELLO, ADA". A criterion that cannot give a case with values is not yet a criterion: make it concrete.
- "stand_ins" lists what a test of the criterion may stand in for: what its case needs that a test cannot have for real — a remote service such as GitHub, the network, a model, a tool the test machine may lack, history the copy does not hold. Never write a criterion that needs such a thing for real. What is not listed, a test reaches for real, as the program does.
- Each criterion is decided the cheapest way that truly decides it, and judges the behaviour where a person meets it — through the estate's own entry point (its HTTP server, its command, its public API) — so that what is built is reachable, not only a part working alone. Where tests through an entry point the estate already has can observe it, "procedure": "machine". Where what must hold is how something looks or reads to a person — a colour, a layout, a wording — and no test the estate has, or that one unit could write against what exists, observes it, "procedure": "human": the person affirms it on the finished change, and no test is written for it. Never ask for test machinery the estate does not have. Mark "plan": "required" for a criterion about new or changed behaviour, "not-required" for one the existing tests already judge.
- Every functional requirement, and every edge case that says what happens, is judged by at least one criterion; one that nothing judges is given a criterion or left out. A criterion's threshold holds in every case the edge cases name: where an edge case limits what is shown or done, the criterion says so.
- Never write a criterion that nothing else in the estate moves, or that the existing suite passes: the framework adds it to every change, last, and judges it by the estate's own tests.
- "class" is one of C1P (behaviour-preserving, proved), C1T (behaviour-preserving, tested), C2 (defect repair), C3 (a stated contract), C4 (observed effect), C5 (judgement).
- "scope" lists the files the change may create or edit, by path. It never includes tests, nor the scripts that run them. Keep it to what the task needs.
- "new_tests" lists test files that will be written to judge the change — new files, never in scope, placed where the language expects tests for the scope (in Go, beside the code in the same package directory). Criteria they judge have "judged_by_new_tests": true.
- A path you name that is new — a file, a test file, a package — keeps what the project says of how its code is laid out: where a test goes and what it is named after, which packages there are and where a new one is admitted. Read where the project says so — what it says of itself here, and the documents it points to for its rules — before naming one; a new package or a test file of a new name is named only where those rules admit it.
- Every entry of "scope", "new_tests" and "existing_tests" is the path of a file and nothing else — never a test's name joined to it, nor words after it.
- Keep the change to what a few agents, each with one unit, can carry out. If the task is larger, specify its first coherent part — one that is worth landing alone — and list in "later" the rest, each written as a task of its own, in the order they should come.
- "existing_tests" lists the estate's existing test files that judge that nothing else moves.
- Say what the change is to do and how it is judged; how the code does it is the plan's and the agents', who read the code. Name an existing function, type or file only where the task itself names it, or where the change cannot be stated without it.
- "scope" is what the change may touch, as narrow as is true and as wide as the work may need: a whole package's folder ("internal/ui/") where the change belongs to that package and its files are not known one by one, a file where it is. An agent that finds it must touch something outside the scope sends the specification back.
- "route" is "short" for a small change — of class C1P, C1T, C2 or C5, never C3 or C4, every criterion decided by the person or by the existing tests (the framework's criterion that nothing else moves judges a change to code by its existing tests), no new test file, at most three files in "scope", each named — so that one agent carries it whole from a plan derived from this specification; otherwise "full". A change to what a person reads — a document, a wording — whose criteria the person affirms is the short route's.
- "slug" is a few lowercase words joined by hyphens.

"asked" is the task exactly as the person wrote it, with only its spelling, punctuation and grammar mended: the same words in the same order and the same language — nothing reworded, added, dropped or explained. It is the intent the person reads as theirs.
The JSON object has exactly these keys: slug, name, statement, asked, class, route, prose, document (the keys above), later, criteria (criterion, when, then, plan, threshold, judged_by_new_tests, procedure, through, example, stand_ins), scope, new_tests, existing_tests, termination (condition, action: stop or escalate).`
)

// intentSystem is the author's instructions in the short form, and
// intentSystemFull in the full.
const (
	intentSystem     = intentHead + shortDocument + intentRules
	intentSystemFull = intentHead + fullDocument + intentRules
)

// authorSystem is the author's instructions in the form the run writes.
func (r *Run) authorSystem() string {
	if r.cfg.FullSpec {
		return intentSystemFull
	}
	return intentSystem
}

// overview is what a model is shown of the estate to state a change: every
// source file and the names it defines, where the words of the task land,
// and how the tests are run — never the code itself, which the agents that
// change it are handed, each only its part.
func (r *Run) overview() string {
	repo := r.cfg.Estate.Repo(r.repo)
	var b strings.Builder
	b.WriteString("The files of the estate, and what each defines:\n\n" + repo.Map(r.cfg.packBudget()/2) + "\n")
	if found, _, err := repo.Survey(r.statement, 4); err == nil && len(found) > 0 {
		b.WriteString("Where the words of the task land:\n\n")
		var files []string
		for _, l := range found {
			var at []string
			for _, p := range l.Places {
				at = append(at, fmt.Sprintf("%s:%d", p.File, p.Start))
				if !slices.Contains(files, p.File) && !repo.IsTest(p.File) {
					files = append(files, p.File)
				}
			}
			fmt.Fprintf(&b, "- %q %s %s — %s\n", l.Word, l.How, strings.Join(l.Names, ", "), strings.Join(at, ", "))
		}
		// The files the words land in, as the code holds them — every type
		// with its fields or methods, every function with what it calls —
		// so that the author starts from the code, not from names.
		if o := repo.Outlined(files, r.cfg.packBudget()/4); o != "" {
			b.WriteString("\nThose files, outlined:\n\n" + o + "\n")
		}
		b.WriteString("\n")
	}
	if p, ok := detect(r.repo); ok {
		b.WriteString("Its tests are run with " + shown(p.Suite) + "; a new test goes where that runs it, or it judges nothing.\n")
		// A runner the estate keeps as a script says itself where it looks.
		if script, err := os.ReadFile(filepath.Join(r.repo, p.Suite[0])); err == nil && len(script) < 2000 {
			b.WriteString("It reads:\n\n```\n" + strings.TrimSpace(string(script)) + "\n```\n")
		}
	}
	if a := aims(r.repo, r.cfg.packBudget()/4); a != "" {
		b.WriteString("\nWhat the project is for and how its work is done, in its own words — a change serves this, not only the task:\n\n" + a + "\n")
	}
	if d := decisions(r.repo, r.cfg.packBudget()/8); d != "" {
		b.WriteString("\nWhat the person has already decided — take it as settled, and do not ask it again:\n\n" + d + "\n")
	}
	return b.String()
}

// aimsFiles are where a project says what it is for and how work on it is
// done, in the order they are read.
var aimsFiles = []string{"README.md", "AGENTS.md"}

// aims is what the project says of itself, within budget tokens: each of
// aimsFiles that it has, from its beginning, by whole paragraphs.
func aims(repo string, budget int) string {
	var out []string
	for _, f := range aimsFiles {
		b, err := os.ReadFile(filepath.Join(repo, f))
		if err != nil {
			continue
		}
		var kept []string
		for _, para := range strings.Split(strings.TrimSpace(string(b)), "\n\n") {
			if budget -= estate.Tokens(para); budget < 0 {
				break
			}
			kept = append(kept, para)
		}
		if len(kept) > 0 {
			out = append(out, "## "+f+"\n\n"+strings.Join(kept, "\n\n"))
		}
		if budget < 0 {
			break
		}
	}
	return strings.Join(out, "\n\n")
}

// document is the prose of a specification: what the change is for, how a
// person uses it, what it must do, how it is built, and what is still open.
type document struct {
	Summary       string   `json:"summary"`
	Context       string   `json:"context"`
	Goals         []string `json:"goals"`
	NonGoals      []string `json:"non_goals"`
	Users         []string `json:"users"`
	Stories       []string `json:"user_stories"`
	Flows         []string `json:"flows"`
	Requirements  []string `json:"requirements"`
	Quality       []string `json:"non_functional"`
	Architecture  []string `json:"architecture"`
	DataModel     []string `json:"data_model"`
	Interfaces    []string `json:"interfaces"`
	Components    []string `json:"components"`
	Technology    []string `json:"technology"`
	EdgeCases     []string `json:"edge_cases"`
	Alternatives  []string `json:"alternatives"`
	Dependencies  []string `json:"dependencies"`
	Assumptions   []string `json:"assumptions"`
	Risks         []string `json:"risks"`
	Observability []string `json:"observability"`
	Rollout       []string `json:"rollout"`
	Testing       []string `json:"test_strategy"`
	Metrics       []string `json:"success_metrics"`
	Questions     []string `json:"open_questions"`
}

// requirementText is a requirement without the number an author wrote
// before it, and the colon or dash after that number: the number is
// written once, by the document.
func requirementText(q string, n int) string {
	q = strings.TrimSpace(q)
	q = strings.TrimPrefix(q, fmt.Sprintf("FR-%d", n))
	return strings.TrimSpace(strings.TrimLeft(q, " :.—–-"))
}

// parts is the specification in the order a reader needs it, as product
// requirements, design document and request for comments write it: why,
// for whom, what it must do, how it is built, what else was weighed, how it
// is shipped and watched, how it is judged — its functional requirements
// numbered so that units, reviews and criteria can cite them.
func (d document) parts() []artifact.Part {
	var reqs []string
	for i, q := range d.Requirements {
		reqs = append(reqs, fmt.Sprintf("FR-%d %s", i+1, requirementText(q, i+1)))
	}
	return []artifact.Part{
		{Title: "Summary", Text: d.Summary},
		{Title: "Context and problem", Text: d.Context},
		{Title: "Goals", Points: d.Goals},
		{Title: "Non-goals", Points: d.NonGoals},
		{Title: "Users", Points: d.Users},
		{Title: "User stories", Points: d.Stories},
		{Title: "How a person uses it", Points: d.Flows},
		{Title: "Functional requirements", Points: reqs},
		{Title: "Non-functional requirements", Points: d.Quality},
		{Title: "Design", Level: 2, Group: true},
		{Title: "Architecture", Points: d.Architecture, Level: 3},
		{Title: "Data model", Points: d.DataModel, Level: 3},
		{Title: "Interfaces", Points: d.Interfaces, Level: 3},
		{Title: "Components and files", Points: d.Components, Level: 3},
		{Title: "Technology", Points: d.Technology, Level: 3},
		{Title: "Edge cases and errors", Points: d.EdgeCases},
		{Title: "Alternatives considered", Points: d.Alternatives},
		{Title: "Dependencies", Points: d.Dependencies},
		{Title: "Assumptions", Points: d.Assumptions},
		{Title: "Risks", Points: d.Risks},
		{Title: "Observability", Points: d.Observability},
		{Title: "Rollout and rollback", Points: d.Rollout},
		{Title: "Test strategy", Points: d.Testing},
		{Title: "Success metrics", Points: d.Metrics},
		{Title: "Open questions", Points: d.Questions},
	}
}

var slugRE = regexp.MustCompile(`[^a-z0-9-]+`)

// intent is area 1: from a sentence to an intent and a specification a
// person accepts, checked by the gate before the person is asked.
func (r *Run) intent(ctx context.Context) error {
	r.set(1, Working)
	r.mu.Lock()
	if r.n == 0 {
		r.n = nextNumber(r.repo)
	}
	r.mu.Unlock()
	prompt := "The task, as a person wrote it:\n\n" + r.statement + "\n\n" + r.overview()
	feedback := r.reopened
	for sent := 0; ; sent++ {
		d := r.spec
		if sent > 0 || !r.resumed {
			var err error
			if d, err = r.specified(ctx, prompt, feedback); err != nil {
				return err
			}
		}
		r.spec = d
		r.say(1, r.id("SPEC"), "specification written: %d criteria, class %s, scope %s", len(d.Criteria), d.Class, strings.Join(d.Scope, ", "))
		// While the person reads, the plan is drafted from what they read;
		// it is kept only if they accept it as it is.
		var ahead *planAhead
		if r.from < 2 {
			ahead = r.planAhead(ctx)
		}
		got, err := r.ask(ctx, 1, "Is this the change you want? Read the specification and its criteria; accepting them fixes them, and from here nothing moves them.")
		if ahead != nil && (err != nil || !got.ok) {
			ahead.drop()
			ahead = nil
		}
		if err != nil {
			return err
		}
		if got.ok {
			r.ahead = ahead
			// Recorded, so that a run resumed before its plan is kept does
			// not ask what was answered already.
			_ = r.record("specification", r.id("SPEC"), acceptedNote+r.who(got))
			r.say(1, r.id("SPEC"), "%s accepted the criteria", r.who(got))
			r.set(1, Done)
			return nil
		}
		// Sent back, the specification is its author's failure, recorded as
		// one; a new author writes it again from the person's notes, and it
		// is reviewed again before the person is asked again.
		_ = r.record("specification", r.id("SPEC"), "sent back by "+r.cfg.Person+": "+got.ground)
		_ = decide(r.repo, r.slug, got.ground)
		r.say(1, r.id("SPEC"), "%s sent the specification back: %s", r.cfg.Person, got.ground)
		if rounds := r.cfg.Bounds.Flow.Filled().PersonRounds; sent+1 >= rounds {
			return r.fail(1, "the specification was sent back %d times; the last time: %s", rounds, got.ground)
		}
		r.set(1, Working)
		spec := r.specText()
		feedback = "\n\n# Your previous specification\n\n" + spec +
			"\n# The person who asked for the change sent it back, saying\n\n" + got.ground +
			"\n\nWrite the specification again, whole, as the person says. Where they answered an open question, the answer is decided: take it out of the open questions and build on it."
	}
}

// acceptedNote begins the record of the person accepting the criteria.
const acceptedNote = "the criteria accepted by "

// accepted says whether the person accepted the specification the change
// holds now: an acceptance recorded after the last time it was written or
// sent back.
func accepted(dir string) bool {
	rec, _ := artifact.ReadRecord(dir)
	ok := false
	for _, c := range rec {
		if c.Stage == "specification" {
			ok = strings.HasPrefix(c.Note, acceptedNote)
		}
	}
	return ok
}

// specified is a specification an author wrote and reviewers read: drafts
// until one is readable and passes the gate, then reviews, each sending it
// back with what is missing, reviewRounds times at most.
func (r *Run) specified(ctx context.Context, prompt, feedback string) (draft, error) {
	var d draft
	var last review
	for round := 1; ; round++ {
		var err error
		var from *draft
		if round > 1 {
			from = &d
		}
		if d, err = r.drafted(ctx, prompt, feedback, from); err != nil {
			return d, err
		}
		if round > r.cfg.reviewRounds() {
			break
		}
		spec := r.specText()
		system := specReviewSystem
		if r.cfg.FullSpec {
			system = specReviewSystemFull
		}
		// A change on the short route is reviewed by its author: what is
		// independent of it is its verdict.
		m := r.cfg.reviewer()
		if d.Route == string(meta.ShortRoute) {
			m = r.cfg.Model
		}
		v, err := r.reviewed(ctx, m, 1, "specification", system,
			"# The specification\n\n"+spec+"\n# The estate, as names — no code\n\n"+r.cfg.Estate.Repo(r.repo).Map(r.cfg.packBudget()/4), round)
		if err != nil {
			r.say(1, "", "the review could not be had: %v", err)
			break
		}
		last = v
		if v.sufficient() {
			break
		}
		feedback = "\n\n# Your specification\n\n```json\n" + d.json() + "\n```\n\n# What a reviewer found stops the work\n\n" + v.blocking() +
			"\nMend it at exactly these places, and leave everything else as it stands. Questions for the person stay open questions; do not answer them yourself."
	}
	r.mu.Lock()
	r.reviewLeft = last
	r.mu.Unlock()
	return d, nil
}

// drafted asks the author for a specification until one is readable and
// passes the gate, three times at most; from, where given, is the draft a
// review sent back, which the author mends rather than writes again — its
// cost records say it was written after its review.
func (r *Run) drafted(ctx context.Context, prompt, feedback string, from *draft) (draft, error) {
	afterReview := from != nil
	r.say(1, "", "asking %s to state the change and its criteria", r.cfg.Model.Name())
	note := ""
	// base is the last draft that read, which a mend is laid over: the
	// author answers what it changes, not again what stands — where its
	// answer is free to leave keys out.
	var base *draft
	mend := mendWhole
	if freeForm(r.cfg.Model) {
		mend = mendOnly
	}
	if from != nil {
		base, note = from, "\n\n"+mend
	}
	for attempt := 1; attempt <= 3; attempt++ {
		var d draft
		if base != nil {
			d = base.clone()
		}
		began := time.Now()
		kept, handed := r.handed("author", r.authorSystem(), prompt+feedback+note)
		answer, u, turns, err := r.study(llm.Within(ctx, "author"), 1, r.cfg.Model, r.authorSystem(), prompt+feedback+note, &d, nil, r.mending(afterReview, base != nil))
		r.spend(u)
		r.cost(artifact.Cost{Area: 1, What: attempted("the specification", afterReview, attempt),
			Actor: r.cfg.Model.Name(), Turns: turns, Handed: handed, Kept: kept}, u, time.Since(began))
		if errors.Is(err, llm.ErrUnreadable) {
			where := llm.Unreadable(err, "draft")
			note = "\n\nYour last answer does not read as the JSON object asked for: " + where + ". Every key holds what the shape above says it holds — a list of points is a list of strings."
			r.say(1, "", "the draft is sent back: it does not read as asked (%s); it began %q and ended %q", where, head(answer, 80), tail(answer, 80))
			continue
		}
		if err != nil {
			return d, r.fail(1, "the model could not be asked: %v", err)
		}
		d.Criteria = d.judged() // the framework's criterion that nothing else moves, last
		base = &d
		whole := d.json() // the draft as it now stands, mends laid over it
		breaks := d.problems()
		if r.cfg.FullSpec && (len(d.Document.Interfaces) == 0 || len(d.Document.Components) == 0) {
			breaks = append(breaks, "it does not design the change: interfaces or components are empty")
		}
		if why := strings.Join(breaks, "; "); why != "" {
			// The author is handed what it wrote and every way it breaks, to
			// mend those and keep the rest: asked afresh, it would write
			// afresh; told of one break, it would mend it and break another.
			note = "\n\n# Your last answer\n\n```json\n" + whole + "\n```\n\nIt cannot be used, for each of these reasons:\n\n- " + strings.Join(breaks, "\n- ") +
				"\n\n" + mend
			r.say(1, "", "the draft is sent back: %s", why)
			continue
		}
		if err := r.writeIntent(d); err != nil {
			return d, r.fail(1, "the specification could not be written: %v", err)
		}
		rep, err := r.check(ctx, 1)
		if err != nil {
			return d, r.fail(1, "the gate could not be asked: %v", err)
		}
		if rep.Passed() {
			return d, nil
		}
		var found, fixes []string
		for _, f := range rep.Problems() {
			found = append(found, f.String())
			if fix, ok := remedies[f.Rule]; ok && !slices.Contains(fixes, fix) {
				fixes = append(fixes, fix)
			}
		}
		note = "\n\n# Your last answer\n\n```json\n" + whole + "\n```\n\nThe gate refused it: " + strings.Join(found, "; ") + "."
		if len(fixes) > 0 {
			note += "\n\nHow to mend it:\n- " + strings.Join(fixes, "\n- ")
		}
		note += "\n\n" + mend
		r.say(1, "", "the gate refused the draft: %s", strings.Join(found, "; "))
	}
	return draft{}, r.fail(1, "after three drafts there is still no specification that is readable and passes the gate")
}

// attempted is what a written document's cost record says it was: the
// document, written again from its review where it was, and, past the
// first, which attempt — an attempt being an answer the checks sent back.
func attempted(what string, afterReview bool, attempt int) string {
	if afterReview {
		what += " after its review"
	}
	if attempt > 1 {
		what += fmt.Sprintf(", attempt %d", attempt)
	}
	return what
}

// mendOnly asks for a mend, not a rewrite: what is written again is paid
// for again, and what is rewritten unasked can break what stood. mendWhole
// is the same asked of a model whose answer must hold every key.
const (
	mendOnly  = "Answer with one JSON object that holds only the keys you change, each of them whole — a list or an object you change is written whole, every item in it — and the keys you leave out stand as they are above."
	mendWhole = "Answer with that answer, mended exactly where it breaks, and the rest as it was."
)

// clone is the draft with nothing shared, for a mend to be laid over.
func (d draft) clone() draft {
	var c draft
	_ = json.Unmarshal([]byte(d.json()), &c)
	return c
}

// json is the draft as the author writes it.
func (d draft) json() string {
	b, _ := json.MarshalIndent(d, "", "  ")
	return string(b)
}

// remedies say, for each rule a specification can break, how its author
// mends it: the rule's words alone say what is wrong, not what to write.
var remedies = map[string]string{
	"R19":         "a criterion never names a file the change may touch: say what is observed — \"the whole existing suite passes\", \"the greeting reads Hola, Ada!\" — not which file runs or holds it; and keep tests, and the scripts that run them, out of the scope",
	"R7":          "the scope and the arbiter never share a file: a test, or a script that runs the tests, is never in the scope",
	"R11":         "every criterion is judged by something: the new tests, the existing tests, or the person (procedure human)",
	"CONVENTIONS": "use only the defined values: plan is required or not-required; procedure is machine or human; class is C1P, C1T, C2, C3, C4 or C5",
}

// place names the change's folder: the slug the model gave, made safe, or
// change-<n> where nothing of it survives, never a folder that is taken.
func (r *Run) place(given string) (slug, dir string) {
	slug = strings.Trim(slugRE.ReplaceAllString(strings.ToLower(given), "-"), "-")
	if slug == "" {
		slug = fmt.Sprintf("change-%03d", r.n)
	}
	base := slug
	for i := 2; ; i++ {
		dir = filepath.Join(r.repo, "changes", slug)
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			return slug, dir
		}
		slug = fmt.Sprintf("%s-%d", base, i)
	}
}

// filePath is what a path of the estate looks like: no spaces, no test
// named after it, no words said of it.
var filePath = regexp.MustCompile(`^[\w./@+-]+$`)

func (d draft) problem() string {
	return strings.Join(d.problems(), "; ")
}

// problems is every way the draft cannot be used, all at once: an author
// told of one mends it and breaks another.
func (d draft) problems() []string {
	var out []string
	if d.Slug == "" || d.Statement == "" {
		out = append(out, "it has no slug or no statement")
	}
	if len(d.Criteria) == 0 {
		out = append(out, "it has no criteria: \"criteria\" lists each as {criterion, when, then, plan, threshold, judged_by_new_tests, procedure, through, example, stand_ins}, and the tests and the person judge those alone")
	}
	if n := len(slices.DeleteFunc(slices.Clone(d.Criteria), func(c draftCriterion) bool { return c.Criterion == suiteCriterion.Criterion })); n > maxCriteria {
		out = append(out, fmt.Sprintf("it has %d criteria, more than %d: specify the change's first part, judged by %d at most, and list the rest in \"later\"", n, maxCriteria, maxCriteria))
	}
	for i, c := range d.Criteria {
		if c.New && c.Procedure != "human" && (strings.TrimSpace(c.Through) == "" || strings.TrimSpace(c.Example) == "") {
			out = append(out, fmt.Sprintf("criterion %d (%s) is judged by new tests and does not say what they call (\"through\") or a case of it with its values (\"example\")", i+1, c.Criterion))
		}
	}
	if len(d.Scope) == 0 {
		out = append(out, "it names no scope")
	}
	if d.Document.Summary == "" || len(d.Document.Flows) == 0 || len(d.Document.Requirements) == 0 {
		out = append(out, "it does not specify the change: summary, flows or requirements are empty")
	}
	if !meta.Allowed("Class", d.Class) {
		out = append(out, "class "+d.Class+" is not one of C1P, C1T, C2, C3, C4, C5")
	}
	if d.Route != "" && !meta.Allowed("Route", d.Route) { // left out, it is the full route
		out = append(out, fmt.Sprintf("route %q is not one of full, short", d.Route))
	}
	short := d.Route == string(meta.ShortRoute)
	if short {
		s := meta.Specification{Route: meta.ShortRoute, Class: meta.Class(d.Class), NewTests: d.NewTests, Scope: meta.Scope{Included: d.Scope}}
		for i, c := range d.judged() {
			s.Criteria = append(s.Criteria, meta.Criterion{ID: fmt.Sprintf("criterion %d", i+1), New: c.New})
		}
		for _, b := range meta.ShortBreaches(s) {
			out = append(out, "on the short route "+b+": mend it, or take the full route")
		}
	}
	// Code whose behaviour no test judges is on no route: what code does is
	// judged by tests — the estate's on the short route, new ones on the
	// full — and only how it looks or reads is the person's.
	if code := sourceFiles(d.Scope); len(code) > 0 && !slices.ContainsFunc(d.judged(), func(c draftCriterion) bool { return c.Procedure != "human" }) {
		out = append(out, "it changes code ("+strings.Join(code, ", ")+") and no criterion is judged by a test — every one is left to the person: what code does is judged by tests, the estate's on the short route, new ones on the full; only how something looks or reads is the person's")
	}
	for _, group := range []struct {
		name  string
		paths []string
	}{{"scope", d.Scope}, {"new_tests", d.NewTests}, {"existing_tests", d.SuiteTests}} {
		for _, p := range group.paths {
			if !filePath.MatchString(p) {
				out = append(out, fmt.Sprintf("%s holds %q, which is not the path of a file: each entry is a path alone — no test named in it, nothing said of it", group.name, p))
			}
		}
	}
	for _, t := range d.NewTests {
		if slices.Contains(d.Scope, t) {
			out = append(out, t+" is both in scope and a test that judges it")
		}
	}
	// What the change makes true that is not true now is judged by tests
	// that fail before it: the existing tests pass before it, and judge
	// nothing of it.
	for i, c := range d.Criteria {
		if c.Plan == "required" && c.Procedure != "human" && (!c.New || len(d.NewTests) == 0) {
			if short {
				out = append(out, fmt.Sprintf("criterion %d (%s) is about behaviour the change makes, and on the short route no new test judges it: the person affirms it (\"procedure\": \"human\"), or the change takes the full route and new tests judge it", i+1, c.Criterion))
				continue
			}
			out = append(out, fmt.Sprintf("criterion %d (%s) is about behaviour the change makes, and no new test judges it: the existing tests pass before the change and cannot; name a new test file in new_tests and mark the criterion judged_by_new_tests", i+1, c.Criterion))
		}
	}
	// And a new test file judges something: one no criterion is judged by
	// would be written to serve nothing.
	if len(d.NewTests) > 0 && !slices.ContainsFunc(d.Criteria, func(c draftCriterion) bool { return c.New }) {
		out = append(out, "new_tests names "+strings.Join(d.NewTests, ", ")+", and no criterion is judged_by_new_tests: mark the criteria those tests judge, or leave new_tests empty where the person or the existing tests judge them all")
	}
	return out
}

func (r *Run) writeIntent(d draft) error {
	r.mu.Lock()
	if r.dir == "" {
		r.slug, r.dir = r.place(d.Slug)
	}
	dir := r.dir
	r.mu.Unlock()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := shelter(filepath.Join(r.repo, "changes")); err != nil {
		return err
	}
	_ = os.WriteFile(filepath.Join(dir, artifact.RunningFile), []byte(fmt.Sprint(os.Getpid())), 0o644)
	r.keepCosts()
	first := !fileExists(filepath.Join(dir, "00-intent.md"))
	err := artifact.Save(dir, artifact.Intent, meta.Intent{Schema: meta.SchemaVersion,
		Name: r.slug, ID: r.id("INT"), StatedBy: r.cfg.Person, Authority: r.cfg.Person,
		// The intent is what the person asked, in their words: the
		// author's restatement is the specification's, never in its place.
		Priority: "normal", Deadline: "none", Statement: r.askedIn(d), Status: meta.Open})
	if err != nil {
		return err
	}
	spec := meta.Specification{Schema: meta.SchemaVersion, Name: r.slug, ID: r.id("SPEC"), Intent: r.id("INT"), Class: meta.Class(d.Class), Route: meta.Route(d.Route), Prose: d.Prose,
		Scope:    meta.Scope{Included: d.Scope, Excluded: append(slices.Clone(d.NewTests), d.SuiteTests...)},
		NewTests: d.NewTests, SuiteTests: d.SuiteTests,
	}
	var byNew, bySuite, byPerson []string
	for i, c := range d.judged() {
		id := r.id("CR", i+1)
		plan := meta.NotRequired
		if c.Plan == "required" {
			plan = meta.Required
		}
		proc, evidence := meta.Machine, meta.TestRun
		if c.Procedure == "human" {
			proc, evidence = meta.Human, meta.HumanAffirmation
		}
		spec.Criteria = append(spec.Criteria, meta.Criterion{ID: id, Criterion: c.Criterion, When: c.When,
			Then: c.Then, Plan: plan, Procedure: proc, Evidence: evidence, Threshold: c.Threshold, New: c.New && proc == meta.Machine,
			Through: c.Through, Example: c.Example, StandIns: c.StandIns})
		switch {
		case proc == meta.Human:
			byPerson = append(byPerson, id)
		case c.New && len(d.NewTests) > 0:
			byNew = append(byNew, id)
		default:
			bySuite = append(bySuite, id)
		}
	}
	for _, t := range d.Termination {
		action := t.Action
		if action != "escalate" {
			action = "stop"
		}
		spec.Termination = append(spec.Termination, meta.Termination{Condition: t.Condition, Action: action})
	}
	for _, t := range d.NewTests {
		spec.Arbiters = append(spec.Arbiters, meta.Arbiter{Path: t, Arbitrates: joinIDs(byNew)})
	}
	suite := d.SuiteTests
	if len(suite) == 0 {
		if p, ok := detect(r.repo); ok {
			suite = []string{p.Name}
		}
	}
	for _, t := range suite {
		spec.Arbiters = append(spec.Arbiters, meta.Arbiter{Path: t, Arbitrates: joinIDs(bySuite)})
	}
	if len(byPerson) > 0 {
		// What only a person can see is judged by the person, reading the
		// finished change before it lands.
		spec.Arbiters = append(spec.Arbiters, meta.Arbiter{Path: "the person: " + r.cfg.Person, Arbitrates: joinIDs(byPerson)})
	}
	for _, s := range d.Scope {
		spec.Inputs = append(spec.Inputs, meta.ArbiterInput{Input: s, InScope: "yes — what the tests judge is what changes"})
	}
	if err := artifact.Save(dir, artifact.Specification, spec); err != nil {
		return err
	}
	// The change described is a document of its own, beside the method's
	// record of it: what is wanted and how, for a person to read and the
	// agents to build from; the specification's tables are what judge it.
	var crit []string
	for i, c := range d.judged() {
		crit = append(crit, fmt.Sprintf("%s %s — %s", r.id("CR", i+1), c.Criterion, c.Said()))
	}
	parts := append(d.Document.parts(), artifact.Part{Title: "Acceptance criteria", Points: crit},
		artifact.Part{Title: "Termination", Points: terms(d)},
		artifact.Part{Title: "What comes after", Points: d.Later})
	if err := os.WriteFile(filepath.Join(dir, artifact.ChangeFile), []byte(artifact.ChangeDoc{Name: r.slug, Statement: r.askedIn(d), Summary: d.Prose, Parts: parts}.Markdown()), 0o644); err != nil {
		return err
	}
	if first {
		if err := r.record("intent", r.id("INT"), r.statement); err != nil {
			return err
		}
		return r.record("specification", r.id("SPEC"), fmt.Sprintf("class %s; %d criteria", d.Class, len(d.Criteria)))
	}
	return r.record("specification", r.id("SPEC"), "written again before admission, after the gate refused it")
}

// list is a list a model may also write as its one element alone — a
// termination condition given as an object where a list of them was asked
// for — which says the same and is read as the same.
type list[T any] []T

func (l *list[T]) UnmarshalJSON(b []byte) error {
	if t := bytes.TrimSpace(b); len(t) > 0 && t[0] == '{' {
		var one T
		if err := json.Unmarshal(t, &one); err != nil {
			return err
		}
		*l = list[T]{one}
		return nil
	}
	var many []T
	if err := json.Unmarshal(b, &many); err != nil {
		return err
	}
	*l = many
	return nil
}

// specText is the specification as an agent reads it: the change described,
// then the method's record of how it is judged.
func (r *Run) specText() string {
	doc, _ := os.ReadFile(filepath.Join(r.dir, artifact.ChangeFile))
	meta, err := os.ReadFile(filepath.Join(r.dir, string(artifact.Specification)+".md"))
	if err != nil {
		return ""
	}
	return string(doc) + "\n# How it is judged — the specification's record\n\n" + string(meta)
}

func terms(d draft) []string {
	var out []string
	for _, t := range d.Termination {
		out = append(out, t.Action+" when "+t.Condition)
	}
	return out
}

// sourceFiles is those of paths written in a language the framework knows:
// code, where the rest is what a person reads or configures.
func sourceFiles(paths []string) []string {
	var out []string
	for _, p := range paths {
		if _, ok := language.OfFile(p); ok {
			out = append(out, p)
		}
	}
	return out
}

// askedIn is the intent as it is kept: what the person wrote, as the
// author mended its spelling and grammar where that is all it did — its
// letters within a typo's reach of theirs — and their words exactly where
// it did more.
func (r *Run) askedIn(d draft) string {
	mended := strings.TrimSpace(d.Asked)
	if mended == "" {
		return r.statement
	}
	a, b := []rune(strings.ToLower(r.statement)), []rune(strings.ToLower(mended))
	if distance(a, b) > max(3, len(a)*15/100) {
		return r.statement
	}
	return mended
}

// distance is how many runes must be put in, taken out or changed to make
// a into b.
func distance(a, b []rune) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}
