package flow

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/igannytskyi/iflow/internal/language"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/method/meta"
)

// Area 4 is a graph of units, carried by one scheduler. Each unit writes
// its tests and its code, one agent, and waits for the units before it in
// the plan whose files it shares or reads; the last waits for all. A unit
// is carried as soon as what it waits for is done, at once with every
// other unit that is ready. What comes of a unit is one of a few outcomes,
// and what each leads to is the table in next:
//
//	outcome          what follows
//	candidate        it is kept, and the units waiting on it may go
//	holds            the change asks for what holds already: area 4 ends
//	tests leave      what its tests wrote where they ran is its to mend: carried again, once
//	cannot           the plan goes back to its planner, once; where what
//	                 must change is outside the specification's scope, the
//	                 specification goes back to its author, once
//	failed           area 4 stops, saying why
//
// A unit sent to be carried again while it is still being carried is
// carried again once that carrying ends; what that carrying produced is
// set aside, never kept.

// outcome is what came of carrying a unit.
type outcome int

const (
	outCandidate outcome = iota
	outHolds
	outTestsLeave
	outCannot
	outSentBack
	outFailed
)

// unitState is where a unit stands in area 4.
type unitState int

const (
	waiting unitState = iota
	running
	done
)

// dependencies is, for every unit, the units it waits for: every earlier
// unit whose files it shares or reads — it builds on what that unit left —
// and, for the last, every other.
func (r *Run) dependencies() [][]int {
	deps := make([][]int, len(r.units))
	last := len(r.units) - 1
	for i := range r.units {
		for j := range i {
			if i == last || r.units[i].buildsOn(r.units[j]) {
				deps[i] = append(deps[i], j)
			}
		}
	}
	return deps
}

// finished is one carrying ended: which unit, in which of its carryings.
type finished struct {
	unit, generation int
	carried          carried
	err              error
}

// scheduler carries the plan's units through area 4.
type scheduler struct {
	r       *Run
	prof    profile
	ok      bool
	deps    [][]int
	state   []unitState
	gen     []int // a unit's carrying, raised whenever it is sent to be carried again
	stale   []bool
	results []carried
	doc     meta.Execution
	ends    chan finished
	running int
	// leaves is the units carried again because their tests left files in
	// the estate: once each.
	leaves map[int]bool
}

func (r *Run) execute(ctx context.Context) error {
	r.set(4, Working)
	r.openTree(ctx)
	prof, ok := detect(r.repo)
	n := len(r.units)
	s := &scheduler{r: r, prof: prof, ok: ok, deps: r.dependencies(), state: make([]unitState, n), gen: make([]int, n),
		stale: make([]bool, n), results: make([]carried, n), ends: make(chan finished), leaves: map[int]bool{},
		doc: meta.Execution{Schema: meta.SchemaVersion, Name: r.slug}}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := func(err error) error {
		cancel()
		for s.running > 0 { // nothing is left writing once area 4 has ended
			<-s.ends
			s.running--
		}
		return err
	}
	for {
		s.startReady(ctx)
		if s.running == 0 {
			break
		}
		f := <-s.ends
		s.running--
		if err := s.next(ctx, f); err != nil {
			return stop(err)
		}
	}
	if i := slices.Index(s.state, waiting); i >= 0 {
		return r.fail(4, "%s could not be carried: what it waits for did not come", r.units[i].id)
	}
	r.showChange(ctx)
	if rep, err := r.check(ctx, 4); err != nil || !rep.Passed() {
		return r.fail(4, "the execution does not pass the gate")
	}
	r.set(4, Done)
	return nil
}

// startReady carries every unit that waits on nothing left undone.
func (s *scheduler) startReady(ctx context.Context) {
	for i := range s.r.units {
		if s.state[i] != waiting || !s.ready(i) {
			continue
		}
		s.state[i], s.running = running, s.running+1
		overlays, gen := s.overlays(i), s.gen[i]
		go func() {
			c, err := s.r.carry(ctx, i, overlays, s.prof, s.ok)
			s.ends <- finished{i, gen, c, err}
		}()
	}
}

func (s *scheduler) ready(i int) bool {
	return !slices.ContainsFunc(s.deps[i], func(d int) bool { return s.state[d] != done })
}

// onto is one candidate a unit is carried on: the unit that made it, and
// where its files are kept.
type onto struct {
	unit  int
	files string
}

// overlays is the candidates a unit is carried on: those of every unit it
// waits for, near and far, in the plan's order.
func (s *scheduler) overlays(i int) []onto {
	under := map[int]bool{}
	var walk func(int)
	walk = func(j int) {
		for _, d := range s.deps[j] {
			if !under[d] {
				under[d] = true
				walk(d)
			}
		}
	}
	walk(i)
	var out []onto
	for j := range s.r.units {
		if under[j] && s.results[j].store != "" {
			out = append(out, onto{j, filepath.Join(s.results[j].store, "files")})
		}
	}
	return out
}

// next applies the table: what follows from a carrying that ended.
func (s *scheduler) next(ctx context.Context, f finished) error {
	r, i := s.r, f.unit
	if f.generation != s.gen[i] || s.stale[i] {
		// Sent to be carried again while it was carried: what it made is
		// set aside, and it is carried again.
		s.stale[i], s.state[i] = false, waiting
		return nil
	}
	s.results[i], s.state[i] = f.carried, waiting // ended; what follows says where it stands
	switch s.outcomeOf(f) {
	case outCandidate:
		s.state[i] = done
		return s.keep(i)
	case outHolds:
		var h *holds
		errors.As(f.err, &h)
		return h
	case outTestsLeave:
		var tl *testsLeave
		errors.As(f.err, &tl)
		if s.leaves[i] {
			return r.fail(4, "%v, carried again to mend them", f.err)
		}
		s.leaves[i] = true
		r.say(4, r.units[i].id, "%s is carried again: %v, which is its tests' to mend", r.units[i].id, f.err)
		r.mu.Lock()
		if r.leftBy == nil {
			r.leftBy = map[string][]string{}
		}
		r.leftBy[r.units[i].id] = tl.files
		r.mu.Unlock()
		s.redo(i)
		return nil
	case outSentBack:
		var sb *sentBack
		errors.As(f.err, &sb)
		return sb
	case outCannot:
		r.say(4, r.units[i].id, "%s cannot be done as it was planned: %s", r.units[i].id, f.carried.res.Cannot)
		if out := r.outsideScope(f.carried.res.Blames); len(out) > 0 && !r.back[1] {
			// What must change lies outside what the specification lets the
			// change touch: no plan can mend that, its scope must.
			return &sentBack{area: 1, unit: r.units[i].id, why: fmt.Sprintf(
				"it needs %s changed, which the specification's scope does not hold: %s",
				strings.Join(out, ", "), f.carried.res.Cannot)}
		}
		return &sentBack{area: 2, unit: r.units[i].id, why: "it cannot be done as it was planned: " + f.carried.res.Cannot}
	default:
		return r.fail(4, "%v", f.err)
	}
}

// outcomeOf is what came of a carrying.
func (s *scheduler) outcomeOf(f finished) outcome {
	var h *holds
	var sb *sentBack
	switch {
	case f.err == nil:
		return outCandidate
	case errors.As(f.err, &sb):
		return outSentBack
	case errors.As(f.err, &h):
		return outHolds
	case errors.As(f.err, new(*testsLeave)):
		return outTestsLeave
	}
	// A unit that cannot be done goes back to the step at fault while that
	// step has not been gone back to: the specification, where what must
	// change is outside its scope; the plan, where not.
	if c := f.carried.res; c.Cannot != "" && (!s.r.back[2] || (!s.r.back[1] && len(s.r.outsideScope(c.Blames)) > 0)) {
		return outCannot
	}
	return outFailed
}

// redo sends a unit to be carried again: now, if it is not being carried;
// once its carrying ends, if it is.
func (s *scheduler) redo(i int) {
	s.gen[i]++
	switch s.state[i] {
	case running:
		s.stale[i] = true
	default:
		if s.results[i].store != "" {
			_ = os.RemoveAll(s.results[i].store)
		}
		s.results[i], s.state[i] = carried{}, waiting
	}
}

// keep records a unit's candidate: in the execution document, the last
// carrying of a unit standing for it, and as a crossing of the record.
func (s *scheduler) keep(i int) error {
	r, c, u := s.r, s.results[i], s.r.units[i]
	run := meta.Run{Unit: u.id, Executor: r.cfg.Executor.Name(), Version: r.cfg.Executor.Version(), Terminal: meta.Terminal(c.res.Terminal), Candidate: c.ca}
	cand := meta.Candidate{ID: c.ca, Unit: u.id, StoredAt: "candidates/" + c.ca + "/", Artefacts: strings.Join(c.paths, ", "), ProducedAt: today()}
	if j := slices.IndexFunc(s.doc.Runs, func(x meta.Run) bool { return x.Unit == u.id }); j >= 0 {
		s.doc.Runs[j], s.doc.Candidates[j] = run, cand
	} else {
		s.doc.Runs, s.doc.Candidates = append(s.doc.Runs, run), append(s.doc.Candidates, cand)
	}
	s.doc.Tests = append(slices.DeleteFunc(s.doc.Tests, func(t meta.TestRecord) bool { return t.Unit == u.id }), c.tests...)
	s.doc.Widened = slices.DeleteFunc(s.doc.Widened, func(w meta.Widening) bool { return w.Unit == u.id })
	for _, f := range c.res.Widened {
		s.doc.Widened = append(s.doc.Widened, meta.Widening{Unit: u.id, File: f})
	}
	if err := artifact.Save(r.dir, artifact.Execution, s.doc); err != nil {
		return r.fail(4, "the execution could not be written: %v", err)
	}
	return r.record("execution", c.ca, c.res.Summary)
}

// leftOf is what a unit's tests left in the estate when it was last
// carried, if it is carried again for that.
func (r *Run) leftOf(unit string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.leftBy[unit]
}

// outsideScope is those of files, named by an agent as keeping its unit
// from being done, that exist, judge nothing, and lie outside the
// specification's scope: what the change must touch and may not.
func (r *Run) outsideScope(files []string) []string {
	var out []string
	for _, f := range files {
		f = filepath.ToSlash(filepath.Clean(strings.TrimSpace(f)))
		if f == "." || inScope(f, r.spec.Scope) || slices.Contains(r.spec.NewTests, f) || slices.Contains(r.spec.SuiteTests, f) || r.declaresTests(f) {
			continue
		}
		if _, err := os.Stat(filepath.Join(r.repo, f)); err == nil && !slices.Contains(out, f) {
			out = append(out, f)
		}
	}
	return out
}

// declaresTests says whether file, in the estate, declares a test in its
// language's own form: a file that judges, which no scope holds.
func (r *Run) declaresTests(file string) bool {
	b, err := os.ReadFile(filepath.Join(r.repo, file))
	return err == nil && len(language.TestsDeclared(file, b)) > 0
}
