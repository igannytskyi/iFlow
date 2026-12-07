package flow

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/igannytskyi/iflow/internal/agent/llm"
	"github.com/igannytskyi/iflow/internal/estate"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/method/meta"
)

// testSetup is how a test reaches the state it judges, told alike to the
// planner who writes a tests unit's brief and to the agent who writes the
// tests: a test that drives the whole program instead fails for what the
// program does on the way, which no code unit can mend (bench, 12-02: a
// unit's agent read 58 turns before it found its tests ran a real flow).
const testSetup = "A test sets up the state it judges the way the example test you are shown does, with the helpers beside it; it never drives the whole program to reach that state — a fake model answering the program's own prompts, a service started to reach a screen — where a helper sets the state directly."

const plannerSystem = `You divide a specified change into units of work. Each unit is carried out by an agent that sees its own unit — the brief you write, the files it may change, the code around them — and the specification's decisions; it never sees the person or the other units' briefs. You answer with one JSON object and nothing else.

Rules you must follow:
- Tests come first: one or more units of kind "tests", whose scope is only among the new test files you are given; each new test file is written by exactly one tests unit, whole — a file too large for one is two files, never two units on one. They judge the change from outside, calling the code by the names the code units will give it; they never define what the change itself provides — only fakes of what it depends on. ` + testSetup + ` A tests unit is done when its test files are written: its tests fail until the code units come after it, so it never runs the suite or waits to see them pass.
- Then units of kind "code", whose scope is only among the files the change may touch. Their order is derived from what each provides and uses: a unit is carried after every unit whose names it uses. Say in "uses" every name of another unit's provides a unit builds on, and nothing more — a field or a method by its type and name, as Config.Floor. A unit never defines what another unit provides. Keep a unit to one coherent piece; wiring something into what exists is a unit of its own when it touches another file.
- "provides" of a code unit is the contract: every name it declares that another unit or the tests use, each as {"file": where it is declared, "name": the name it is called by, "kind": one of "function", "method", "type", "field", "variable", "constant", "of": for a field or a method, the type it belongs to, "signature": its declaration in the estate's language, without a body} — for Go, {"file": "server.go", "name": "NewServer", "kind": "function", "signature": "func NewServer(c *Catalog, clock Clock) *Server"}. A field added to a type is a "field" whose signature is the field as the type declares it — in Python and JavaScript, "name: type" and "name" — and whose "of" is the type. The framework declares every provision itself, before the tests, from exactly what you write here. Provides lists only names the unit adds: a name that exists already, whose body or type the unit changes, is not provided — what it changes belongs in its tasks. Every agent is handed every unit's provides, and the tests call exactly these.
- "uses" of a unit is the names, from other units' provides, that it builds on — exactly as they are named there. A unit uses only what an earlier unit provides. A test is never in "uses": which tests a code unit must pass, the framework knows from the tests units' ledger.
- "reads" of a unit is the files outside its scope that it builds on — a helper it calls, a test whose setup it follows — each a file that exists, or one another unit of the plan writes. Its agent is handed each whole: what exists as it is, what another unit writes as that unit left it.
- A unit fits what one agent is handed: its brief, the specification's decisions, and the files it changes, whole, within the budget you are told, with each file's weight. An agent does its best work on the least it needs: a unit whose files to change do not fit is two units. A file it reads is handed whole where it fits beside them, by its outline where not; read a file only when the unit builds on it.
- Every criterion is assigned to at least one code unit; the last code unit carries the criterion that nothing else moves. A tests unit carries the criteria its tests judge. A criterion the person decides needs no test: assign it to the code unit that makes it true.
- A unit relies only on what exists — as the estate you are shown says — or on what an earlier unit provides. Never on a helper, method or ability you assume is there: if it is not in what you are shown, a unit provides it first, or the unit does without it.
- Each unit is written as a ticket complete for someone who has read nothing else: its objective; the requirements (FR-n) and criteria it serves; what it relies on that exists or that earlier units provide; its tasks in order; the names and signatures it provides, exactly — the same in the tests units and the code units; its constraints (what not to touch or change); its edge cases; and when it is done.

The JSON object has exactly these keys:
- "approach": {"summary": one paragraph, "steps": points in order, "risks": points}
- "units": a list of {"title", "kind": "tests" or "code", "scope": [paths], "criteria": [criterion ids], "requirements": [FR ids], "objective": one paragraph, "relies_on": [points], "tasks": [points, in order], "provides": [{"file", "name", "kind", "of", "signature"}], "uses": [names], "reads": [paths], "constraints": [points], "edge_cases": [points], "done_when": [points]}`

// planDraft is what the planner answers.
type planDraft struct {
	Approach struct {
		Summary string   `json:"summary"`
		Steps   []string `json:"steps"`
		Risks   []string `json:"risks"`
	} `json:"approach"`
	Units tickets `json:"units"`
}

// plan is area 2: the specification divided into units by an agent that
// reads it and the outline of what it touches, and each unit described for
// the agent that will carry it out. What the planner proposes is held to the
// method by code before it is written: tests first, scopes within what the
// specification allows, every criterion covered.
// drafting is what planning came to before anything is kept: the units and
// the approach, who planned them — or why no plan holds — and, where the
// planner found the specification's scope too narrow, that.
type drafting struct {
	units    []unit
	approach []artifact.Part
	planner  string
	fault    *sentBack
}

// drafting plans the specification as it stands: the planner writes the
// plan, a reviewer reads it, and the planner mends what the review found
// blocking, reviewRounds times at most. It keeps nothing but the costs,
// the reviews and the record of what was said.
func (r *Run) drafting(ctx context.Context, byTests []string, feedback string) drafting {
	if r.spec.Route == string(meta.ShortRoute) {
		return r.derived()
	}
	if r.cfg.One && !r.cfg.Whole && len(r.spec.NewTests) > 0 {
		if lines, fits := r.fitsOne(); fits {
			return r.derivedChange(lines)
		}
	}
	var p drafting
	var drafted, from *planDraft
	for round := 1; ; round++ {
		p.units, p.approach, p.planner, drafted = r.planned(ctx, byTests, feedback, from)
		if r.scopeFault != nil {
			p.fault, r.scopeFault = r.scopeFault, nil
			return p
		}
		if p.units == nil || round > r.cfg.reviewRounds() {
			return p
		}
		spec := r.specText()
		text := planText(p.units, p.approach)
		v, err := r.reviewed(ctx, r.cfg.reviewer(), 2, "plan", planReviewSystem, "# The specification\n\n"+spec+"\n# The plan\n\n"+text+
			"\n# What exists where the change works — every definition by its first line\n\n"+r.signatures(), round)
		if err != nil {
			r.say(2, "", "the review could not be had: %v", err)
			return p
		}
		if v.sufficient() {
			return p
		}
		from = drafted
		feedback = "\n\n# Your plan\n\n```json\n" + drafted.json() + "\n```\n\nIts units, by number:\n\n" + drafted.numbered() +
			"\n# What a reviewer found stops the work\n\n" + v.blocking() + "\nMend it at exactly these places, and leave everything else as it stands."
	}
}

// planAhead is planning begun while the person reads the specification:
// the plan of the specification as it was put to them, drafted while they
// read, so that once they accept it the plan is there or nearly. What it
// drafts is exactly what planning after the acceptance would — the same
// specification, the same planner and reviewer — and nothing of it is kept
// until they accept; sent back or stopped, it is cancelled and waited for,
// and only its costs remain.
type planAhead struct {
	cancel context.CancelFunc
	done   chan struct{}
	got    drafting
}

// planAhead begins planning the specification as it stands.
func (r *Run) planAhead(ctx context.Context) *planAhead {
	ctx, cancel := context.WithCancel(ctx)
	a := &planAhead{cancel: cancel, done: make(chan struct{})}
	byTests := r.byTests()
	go func() {
		defer close(a.done)
		a.got = r.drafting(ctx, byTests, "")
	}()
	return a
}

// wait is what the planning ahead came to, once it has.
func (a *planAhead) wait() drafting {
	<-a.done
	return a.got
}

// drop cancels the planning ahead and waits until nothing of it runs: what
// it planned from is about to change.
func (a *planAhead) drop() {
	a.cancel()
	<-a.done
}

// byTests is the criteria the new tests judge.
func (r *Run) byTests() []string {
	var ids []string
	for i, c := range r.spec.Criteria {
		if c.New && len(r.spec.NewTests) > 0 {
			ids = append(ids, r.id("CR", i+1))
		}
	}
	return ids
}

func (r *Run) plan(ctx context.Context) error {
	r.set(2, Working)
	if prof, _ := detect(r.repo); prof.probe != nil {
		if why := r.environment(ctx, prof); why != "" {
			return r.fail(2, "the estate's tools cannot be run where the framework runs them — the environment's to mend, not a model's: %s", why)
		}
	}
	var all []string
	for i := range r.spec.Criteria {
		all = append(all, r.id("CR", i+1))
	}
	byTests := r.byTests()
	feedback := ""
	if r.from == 2 {
		feedback = r.reopened
	}
	var p drafting
	if r.ahead != nil {
		p = r.ahead.wait()
		r.ahead = nil
	} else {
		p = r.drafting(ctx, byTests, feedback)
	}
	if p.fault != nil {
		return p.fault
	}
	units, approach, planner := p.units, p.approach, p.planner
	if err := ctx.Err(); err != nil {
		// Stopped while the plan was asked for: nothing is planned in its
		// place, and the run stops here.
		return err
	}
	if units == nil {
		// No plan was made that holds to the method; none is made up in its
		// place. The person reopens the change from its plan, saying more.
		return r.fail(2, "no plan could be made: %s", planner)
	}
	units = r.withContract(units)
	repo := r.cfg.Estate.Repo(r.repo)
	totalFirm, totalReach := 0, 0
	for i := range units {
		if units[i].isTests() {
			units[i].aoe = "the arbiter only, derived, high"
			continue
		}
		reach, err := repo.Affects(units[i].scope)
		if err != nil {
			return r.fail(2, "the estate could not say what the scope reaches: %v", err)
		}
		firm := 0
		for _, x := range reach {
			if x.Confidence != "low" {
				firm++
			}
		}
		totalFirm, totalReach = totalFirm+firm, totalReach+len(reach)
		units[i].aoe = fmt.Sprintf("%d file(s) reached firmly, %d on a name alone, derived, medium", firm, len(reach)-firm)
	}
	r.units = units
	// What each unit waits for is written as the scheduler will carry it —
	// shared files, what it reads and uses, a criterion's last server — so
	// that the plan's record and every screen's graph say what happens.
	for i, deps := range r.dependencies() {
		var ids []string
		for _, d := range deps {
			ids = append(ids, units[d].id)
		}
		slices.Sort(ids)
		units[i].dependsOn = joinIDs(slices.Compact(ids))
	}
	// doc is the plan described, for plan.md; record, below, is the plan's
	// record in the data model.
	intermediate := "yes — the tests alone fail and nothing ships on them; each code unit leaves the estate building"
	if planner == shortPlanner || planner == oneAgent {
		intermediate = "yes — one unit, which leaves the estate building"
	}
	doc := artifact.PlanDoc{Name: r.slug, Spec: r.id("SPEC"), Phases: "1",
		Intermediate: intermediate,
		Residue:      "none — remove the new tests and what the code units added",
		Coverage: fmt.Sprintf("The units cover all %d criteria. The estate reached %d file(s) from the scope, %d of them firmly.",
			len(all), totalReach, totalFirm),
		Approach: approach, Planner: planner}
	for _, u := range units {
		doc.Briefs = append(doc.Briefs, artifact.Part{Title: u.id + " — " + u.title, Text: u.brief})
		r.say(2, u.id, "%s: %s — %s", u.id, u.title, strings.Join(u.scope, ", "))
	}
	record := r.planRecord(units)
	record.IntermediateValid, record.Residue, record.CoverageText, record.Planner = doc.Intermediate, doc.Residue, doc.Coverage, planner
	if err := artifact.Save(r.dir, artifact.Plan, record); err != nil {
		return r.fail(2, "the plan could not be written: %v", err)
	}
	_ = os.WriteFile(filepath.Join(r.dir, artifact.PlanFile), []byte(doc.Document()), 0o644)
	if err := os.MkdirAll(filepath.Join(r.dir, artifact.UnitsDir), 0o755); err == nil {
		for _, u := range units {
			ticket := "# " + u.id + " — " + u.title + "\n\nScope: " + strings.Join(u.scope, ", ") + "\n\n" + r.goal(u) + "\n"
			_ = os.WriteFile(filepath.Join(r.dir, artifact.UnitsDir, u.id+".md"), []byte(ticket), 0o644)
		}
	}
	if err := r.record("plan", r.id("SPEC"), fmt.Sprintf("%d unit(s), planned by %s", len(units), planner)); err != nil {
		return err
	}
	if rep, err := r.check(ctx, 2); err != nil || !rep.Passed() {
		return r.fail(2, "the plan does not pass the gate")
	}
	r.set(2, Done)
	return nil
}

// planRecord is units as the plan's record in the data model keeps them.
func (r *Run) planRecord(units []unit) meta.Plan {
	p := meta.Plan{Schema: meta.PlanVersion, Name: r.slug, Specification: r.id("SPEC"), Phases: 1}
	for _, u := range units {
		p.Units = append(p.Units, meta.WorkUnit{ID: u.id, Phase: 1, Class: meta.Class(u.class), Scope: u.scope,
			AreaOfEffect: u.aoe, Criteria: u.criteria, DependsOn: splitIDs(u.dependsOn), PreparatoryFor: splitIDs(u.preparatoryFor),
			Kind: u.kind, Title: u.title, Brief: u.brief, Provides: u.provides, Uses: u.uses, Reads: u.reads})
	}
	return p
}

// breaches is every invariant the units, with their contract, break against
// the specification as it was accepted (meta.PlanBreaches), said for the
// planner; or nothing.
func (r *Run) breaches(units []unit) string {
	var spec meta.Specification
	if ok, err := artifact.LoadJSON(r.dir, artifact.Specification, &spec); !ok || err != nil {
		return fmt.Sprintf("the specification could not be read (%v)", err)
	}
	units = r.withContract(units)
	var out []string
	for _, b := range meta.PlanBreaches(r.planRecord(units), spec) {
		// The planner knows its units by their titles, not by the ids they
		// are given after it answers.
		if i := slices.IndexFunc(units, func(u unit) bool { return u.id == b.Unit }); i >= 0 {
			b.Unit = strconv.Quote(units[i].title)
		}
		out = append(out, b.String())
	}
	return strings.Join(out, "; ")
}

// planned asks the planner, up to three times, for units the method can
// accept; it returns nil units, and why, when none came.
func (r *Run) planned(ctx context.Context, byTests []string, feedback string, from *planDraft) ([]unit, []artifact.Part, string, *planDraft) {
	afterReview := from != nil
	spec := r.specText()
	if spec == "" {
		return nil, nil, "the specification could not be read", nil
	}
	repo := r.cfg.Estate.Repo(r.repo)
	var b strings.Builder
	b.WriteString("# The specification\n\n" + spec + "\n# What the units may touch\n\n")
	b.WriteString("New test files, for tests units: " + strings.Join(r.spec.NewTests, ", ") + "\n")
	b.WriteString("Files the change may touch, for code units: " + strings.Join(r.weighed(r.spec.Scope), ", ") + "\n")
	fmt.Fprintf(&b, "What one agent is handed: at most %d tokens — the specification's decisions weigh %d of them; the rest is its brief and its files.\n",
		r.cfg.packBudget(), estate.Tokens(specDecisions(r.dir, true)))
	b.WriteString("Criteria judged by the new tests: " + strings.Join(byTests, ", ") + "\n")
	if r.cfg.Whole {
		b.WriteString("\nThis change is carried whole: exactly one tests unit, writing every new test file and judging every criterion the new tests judge, and exactly one code unit, whose scope is every file the change may touch and which serves every criterion.\n")
	}
	b.WriteString("\n# The estate, as names — no code\n\n" + repo.Map(r.cfg.packBudget()/4))
	b.WriteString("\n# What exists where the change works — every definition by its first line, tests and their helpers among them. A unit relies on these, or on what an earlier unit provides, and on nothing else.\n\n" + r.signatures())
	if ex := r.cfg.Estate.Repo(r.repo).TestExample(r.spec.NewTests, r.cfg.packBudget()/8); ex != "" {
		b.WriteString("\n# A test beside the new tests, whole — how a test there sets up the state it judges; a tests unit's tests set theirs up the same way\n\n" + ex)
	}
	prompt := b.String() + feedback
	var why string
	m := r.cfg.planner()
	// base is the last plan that read, which a mend is laid over.
	var base *planDraft
	mend := planMendWhole
	if freeForm(m) {
		mend = planMend
	}
	if from != nil {
		// A plan a review sent back is mended where it stops the work,
		// and stands everywhere else.
		base, why = from, "\n\n"+mend
	}
	for attempt := 1; attempt <= 3; attempt++ {
		r.say(2, "", "asking %s to divide the work, attempt %d", m.Name(), attempt)
		began := time.Now()
		var p planDraft
		if base != nil {
			p = base.clone()
		}
		kept, handed := r.handed("planner", plannerSystem, prompt+why)
		// The criteria a unit serves are the specification's: chosen among
		// its ids, never written.
		_, u, turns, err := r.study(llm.Within(ctx, "planner"), 2, m, plannerSystem, prompt+why, &p, map[string][]string{"units.criteria": r.criterionIDs()}, r.mending(afterReview, base != nil))
		r.spend(u)
		r.cost(artifact.Cost{Area: 2, What: attempted("the plan", afterReview, attempt), Actor: m.Name(), Turns: turns,
			Handed: handed, Kept: kept}, u, time.Since(began))
		if errors.Is(err, llm.ErrUnreadable) {
			where := llm.Unreadable(err, "planDraft")
			why = "\n\nYour last answer does not read as the JSON object asked for: " + where + ". Every key holds what the shape above says it holds."
			r.say(2, "", "the plan is sent back: it does not read as asked (%s)", where)
			continue
		}
		if err != nil {
			return nil, nil, "the planner could not be asked: " + err.Error(), nil
		}
		base = &p
		// A plan that must write outside the specification's scope says the
		// scope is wrong, not the plan: the planner read the code and found
		// what the change touches. It goes back to the specification's
		// author, with what and why, and to the person — never round the
		// planner, who may not widen what the person accepted.
		if outside := r.planOutsideScope(p); len(outside) > 0 && !r.back[1] {
			r.scopeFault = &sentBack{area: 1, unit: "the plan", why: "the planner, reading the code, found the change must touch " +
				strings.Join(outside, ", ") + ", which the specification's scope does not hold; the plan it made: " + p.Approach.Summary}
			return nil, nil, "the specification's scope is too narrow for the change", nil
		}
		if mended := r.tidy(&p); len(mended) > 0 {
			r.say(2, "", "the framework mended the plan where the method decides: %s", strings.Join(mended, "; "))
		}
		units, problem := r.unitsOf(p)
		r.mu.Lock()
		fault := r.envFault
		r.envFault = nil
		r.mu.Unlock()
		if fault != nil {
			// No planner can mend what a tool could not do: it is not sent
			// back, and the change stops saying whose it is.
			return nil, nil, fault.Error(), nil
		}
		if problem == "" {
			problem = r.breaches(units)
		}
		if problem != "" {
			r.say(2, "", "the plan is sent back: %s", problem)
			// It is handed what it answered and exactly what breaks, to mend
			// that and keep the rest: asked afresh, it would plan afresh, and
			// break something else.
			why = "\n\n# Your last plan\n\n```json\n" + p.json() + "\n```\n\nIts units, by number:\n\n" + p.numbered() +
				"\nIt cannot be used: " + problem + ".\n\n" + mend
			continue
		}
		approach := []artifact.Part{{Title: "How", Text: p.Approach.Summary}, {Title: "In order", Points: p.Approach.Steps},
			{Title: "What could go wrong", Points: p.Approach.Risks}}
		return units, approach, m.Name(), &p
	}
	return nil, nil, "the planner's answers could not be used (" + strings.TrimSpace(strings.TrimPrefix(why, "\n\nYour last plan cannot be used: ")) + ")", nil
}

// planOutsideScope is the files the planner's code units would write that
// lie outside the specification's scope and judge nothing: what the change
// must touch, by the planner's reading of the code, and was not given.
func (r *Run) planOutsideScope(p planDraft) []string {
	var out []string
	for _, pu := range p.Units {
		if meta.UnitKind(pu.Kind) != meta.CodeUnit {
			continue
		}
		for _, f := range pu.Scope {
			f = path.Clean(strings.TrimPrefix(filepath.ToSlash(f), "./"))
			if inScope(f, r.spec.Scope) || slices.Contains(r.spec.NewTests, f) || slices.Contains(r.spec.SuiteTests, f) || r.declaresTests(f) || slices.Contains(out, f) {
				continue
			}
			out = append(out, f)
		}
	}
	return out
}

// shortPlanner is who planned a change on the short route.
const shortPlanner = "derived from the specification: the short route"

// oneAgent is who plans a change one agent carries: nobody — its one unit
// is derived from the specification.
const oneAgent = "derived from the specification: one agent writes the tests and the code"

// fitsOne says how many lines the files the change may touch hold, and
// whether one agent can carry it whole: a folder of the scope counts every
// file under it, a file not there yet nothing.
func (r *Run) fitsOne() (int, bool) {
	lines := 0
	for _, f := range append(slices.Clone(r.spec.Scope), r.spec.NewTests...) {
		_ = filepath.WalkDir(filepath.Join(r.repo, filepath.FromSlash(strings.TrimSuffix(f, "/"))), func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil // what is not there yet weighs nothing
			}
			if b, err := os.ReadFile(p); err == nil {
				lines += bytes.Count(b, []byte("\n"))
			}
			return nil
		})
	}
	return lines, lines <= r.cfg.Bounds.Flow.Filled().OneLines
}

// derivedChange is the plan of a change one agent carries: one change unit,
// its scope the specification's with its new tests, serving every
// criterion; the agent writes the tests and the code together. Nothing is
// divided, so there is nothing for a reviewer of plans to find wrong; what
// the agent makes, tests among them, is judged by assurance.
func (r *Run) derivedChange(lines int) drafting {
	d := r.spec
	var crit []string
	for i, c := range d.Criteria {
		crit = append(crit, fmt.Sprintf("%s %s — when %s, then %s", r.id("CR", i+1), c.Criterion, c.When, c.Then))
	}
	tasks := points(d.Document.Requirements)
	if len(tasks) == 0 {
		tasks = crit
	}
	scope := slices.Clone(d.Scope)
	for _, t := range d.NewTests {
		if !slices.Contains(scope, t) {
			scope = append(scope, t)
		}
	}
	u := unit{title: d.Name, class: d.Class, kind: meta.ChangeUnit, scope: scope, criteria: r.criterionIDs(),
		brief: ticket{Objective: strings.TrimSpace(d.Statement + " " + d.Document.Summary), Tasks: tasks,
			Constraints: points{"touch only " + strings.Join(scope, ", ")}, EdgeCases: d.Document.EdgeCases, DoneWhen: crit}.brief()}
	why := fmt.Sprintf("There was nothing to review apart from the specification: the change fits one agent — the files it may touch hold %d lines, of %d one agent carries — so its plan is derived from the specification, one change unit whose agent writes the new tests and the code together, serving every criterion. Nothing is divided that a reviewer could find wrong; the verdict on what the unit makes, its tests among it, is assurance's, independent of it.", lines, r.cfg.Bounds.Flow.Filled().OneLines)
	if dir := filepath.Join(r.dir, "reviews"); os.MkdirAll(dir, 0o755) == nil {
		kept, _ := filepath.Glob(filepath.Join(dir, "plan-*.md"))
		_ = os.WriteFile(filepath.Join(dir, fmt.Sprintf("plan-%d.md", len(kept)+1)), []byte("# Review of the plan\n\nBy: "+oneAgent+"\n\n"+why+"\n"), 0o644)
	}
	_ = r.record("review", r.id("SPEC"), "the plan derived for one agent: nothing divided, so nothing to review apart from the specification")
	approach := []artifact.Part{{Title: "How", Text: "One agent carries the change whole, from the specification's own words: it writes the tests that decide the criteria and the code that passes them."}}
	return drafting{units: r.number([]unit{u}), approach: approach, planner: oneAgent}
}

// derived is the plan of a change on the short route, which no planner
// divides: one code unit, its scope the specification's, serving every
// criterion (meta.ShortPlanBreaches), its ticket the specification's own
// words. Its review says why there was nothing to review apart from the
// specification, and is kept as every review is.
func (r *Run) derived() drafting {
	d := r.spec
	var crit []string
	for i, c := range d.Criteria {
		crit = append(crit, fmt.Sprintf("%s %s — when %s, then %s", r.id("CR", i+1), c.Criterion, c.When, c.Then))
	}
	tasks := points(d.Document.Requirements)
	if len(tasks) == 0 {
		tasks = crit // a specification resumed keeps its criteria, not its document
	}
	t := ticket{Title: d.Name, Kind: string(meta.CodeUnit), Scope: d.Scope, Criteria: r.criterionIDs(),
		Objective: strings.TrimSpace(d.Statement + " " + d.Document.Summary), Tasks: tasks,
		Constraints: points{"touch only " + strings.Join(d.Scope, ", ")}, EdgeCases: d.Document.EdgeCases, DoneWhen: crit}
	units, problem := r.unitsOf(planDraft{Units: tickets{t}})
	r.mu.Lock()
	r.envFault = nil // said in problem, which stops the change: nothing is sent back here
	r.mu.Unlock()
	if problem != "" {
		return drafting{planner: "the short route's one unit could not be derived: " + problem}
	}
	why := "There was nothing to review apart from the specification: on the short route the plan is derived from it — one code unit, its scope the specification's, serving every criterion — and divides nothing a reviewer could find wrong. The specification was reviewed; the verdict on what the unit makes is assurance's, independent of it."
	if dir := filepath.Join(r.dir, "reviews"); os.MkdirAll(dir, 0o755) == nil {
		kept, _ := filepath.Glob(filepath.Join(dir, "plan-*.md"))
		_ = os.WriteFile(filepath.Join(dir, fmt.Sprintf("plan-%d.md", len(kept)+1)), []byte("# Review of the plan\n\nBy: "+shortPlanner+"\n\n"+why+"\n"), 0o644)
	}
	_ = r.record("review", r.id("SPEC"), "the plan derived on the short route: nothing divided, so nothing to review apart from the specification")
	approach := []artifact.Part{{Title: "How", Text: "The short route: one agent carries the change whole, from the specification's own words."}}
	return drafting{units: units, approach: approach, planner: shortPlanner}
}
