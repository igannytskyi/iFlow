// Package flow carries one task through the path: from a sentence a person
// typed to a change entered into the estate, area by area, each area's
// output written as the artefact the method defines and checked by the gate
// at its boundary before the next area receives it.
//
// The order is fixed here and nowhere else; agents work inside an area and
// never decide what happens next. A person is asked once — to accept the
// criteria — and may refuse at any boundary.
package flow

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/igannytskyi/iflow/internal/agent/harness"
	"github.com/igannytskyi/iflow/internal/agent/llm"
	"github.com/igannytskyi/iflow/internal/console"
	"github.com/igannytskyi/iflow/internal/estate"
	"github.com/igannytskyi/iflow/internal/github"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/method/gate"
	"github.com/igannytskyi/iflow/internal/method/meta"
	"github.com/igannytskyi/iflow/internal/tuning"
)

// Status is where an area stands in a run.
type Status string

// The states an area passes through.
const (
	Idle    Status = "idle"
	Working Status = "working"
	Waiting Status = "waiting for you"
	Done    Status = "done"
	Failed  Status = "stopped"
)

// Step is one thing that happened in a run, as the person watching sees it.
type Step struct {
	At     time.Time
	Area   int
	Text   string
	Object string // an identifier the step produced or concerns, if any
	Bad    bool
}

// Config is what a run is carried out with.
type Config struct {
	// Model states the intent and its specification; Reviewer and Planner,
	// where given, review documents and divide the work, and are Model
	// where not.
	Model    llm.Model
	Reviewer llm.Model
	Planner  llm.Model
	Executor harness.Executor
	// Estate and Gate read and judge the estate; where left out, the
	// estate on disk and the gate over it.
	Estate *estate.Local
	Gate   *gate.Gate
	// Person is who accepts criteria and is named where a person acted.
	Person string
	// BudgetUSD bounds the whole change: every model it asks, in every
	// area, together. A change that would pass it stops, and says so — one
	// that does not fit is a sign something is wrong, not a reason to spend
	// on. Each unit's agent is handed what is left of it.
	BudgetUSD float64
	// Bounds are what the run and its agents are held to — what one agent
	// is handed, how often a person may send a document back, how far an
	// agent reads; their defaults where zero.
	Bounds tuning.Set
	// ReviewRounds, Attempts and RepeatTwice are described below.
	ReviewRounds int
	Attempts     int
	RepeatTwice  bool
	// Whole carries a change as one unit, planned, whatever its size: what
	// the bench sets against dividing it, to learn which lands more often.
	Whole bool
	// One carries a change whose new tests judge it, where it fits one
	// agent, as one unit derived from its specification, with no planner.
	One bool
	// FullSpec has the author write the specification in its full form —
	// a product requirements document, a design document and a request for
	// comments together — rather than the short form: what changes and how
	// it is judged, the design left to the plan.
	FullSpec bool
	// GitHub, where given and the estate's origin is on GitHub, keeps the
	// estate a checkout of its origin: a new change starts from it brought
	// up to origin, a landing is entered on it so brought up and committed
	// on the change's own branch, and what entered is offered for review as
	// a pull request of its own, laid alone on origin's branch; the estate's
	// branch moves only by the merge. Nil leaves the estate as it is.
	GitHub *github.Client
	// Worktrees, where given, is where an intent whose estate is a
	// repository is worked in a worktree of its own, on its own branch,
	// its agents writing straight into it; where "", units are carried in
	// copies of the estate.
	Worktrees string
	// Tape, where the run's answers are recorded or replayed, takes the
	// outcomes of the checks its agents run too.
	Tape *llm.Tape
}

func (c Config) reviewer() llm.Model { return orModel(c.Reviewer, c.Model) }
func (c Config) planner() llm.Model  { return orModel(c.Planner, c.Model) }

func orModel(m, otherwise llm.Model) llm.Model {
	if m != nil {
		return m
	}
	return otherwise
}

// Rounds of review, attempts of the first rung, and how a claim to repeat
// is tested at landing: what the bench varies to learn what each is worth.
// Zero is the default.
//
//	ReviewRounds  how often a specification or a plan is reviewed and
//	              written again before the person or the executor sees it;
//	              the bounds' where zero
//	Attempts      how many one-shot answers a unit gets before its agent;
//	              the bounds' where zero
//	RepeatTwice   a claim to repeat is run twice at landing and the two set
//	              against each other; where false, the default, it is run
//	              once more and set against the output its evidence kept —
//	              two runs, as the rule asks, not three

func (c Config) reviewRounds() int {
	if c.ReviewRounds > 0 {
		return c.ReviewRounds
	}
	return c.Bounds.Flow.Filled().ReviewRounds
}

func (c Config) packBudget() int { return c.Bounds.Flow.Filled().PackTokens }

// Run is one task on its way along the path.
type Run struct {
	cfg  Config
	repo string

	mu        sync.Mutex
	statement string
	slug, dir string
	n         int
	areas     [7]Status
	steps     []Step
	agent     map[string][]harness.Event // per unit
	question  string
	asked     int // questions asked so far
	answer    chan decision
	spent     llm.Usage
	costs     []artifact.Cost
	unkept    []artifact.Cost // recorded before the change had a folder
	finished  bool
	changed   func()

	spec draft
	// settles are escalations this task is meant to close.
	settles []string
	// handovers counts what agents were handed; unkeptHanded is what was
	// handed before the change had a folder, as path and text.
	handovers    int
	unkeptHanded [][2]string
	// reviewLeft is what the last review of the specification still found,
	// which the person is shown beside it.
	reviewLeft review
	units      []unit
	cands      map[string]string    // unit → candidate folder
	tree       *intentTree          // the intent's worktree, where it is worked in one
	ledger     []meta.TestRecord    // the test ledger: every test kept, the criterion it judges, the unit that wrote it
	widened    map[string][]string  // by unit, the files it was given beyond its plan
	held       map[string]heldTests // by unit, its tests as they were held to their criteria while it worked
	heldRounds map[string]int       // by unit, how often its tests were found wrong as they were written
	scopeFault *sentBack            // the planner found the specification's scope too narrow
	ahead      *planAhead           // the plan drafted while the person reads the specification
	stopRun    context.CancelFunc   // ends what the run is doing, where it stands
	checked    string               // what the last checks found failing said, kept with the stop
	overspent  bool                 // the change spent its budget
	// leftBy is, for a unit carried again, the files its tests left in the
	// estate when its check ran them: the tests' to mend.
	leftBy map[string][]string
	// from is the area a reopened change is carried again from, 0 for a new
	// one; reopened is what its author or planner is handed of why.
	from     int
	reopened string
	// resumed says the specification already written is put to the person
	// as it is, not written again.
	resumed bool
	// redo, in a run resumed, is why what was executed is executed again:
	// the edits of another change that landed since overlap it.
	redo string
	// reoffer, in a run resumed after it landed, is the landing whose
	// commit could not be offered for review: all the run does is offer it.
	reoffer *meta.Landing
	// back is the areas a later step has sent the change back to in this
	// run: each, once.
	back map[int]bool
	// refusals is how many times the person did not affirm the finished
	// change, and mend what they said the last time.
	refusals int
	mend     string
	// mendBy is who did not affirm it: the person, where empty, or the
	// reviewer of a change unit's tests.
	mendBy string
}

type decision struct {
	ok     bool
	ground string
	by     string // who answered, and how, where not the person reading it
}

// who is who gave d: as the answer says, or the person.
func (r *Run) who(d decision) string {
	if d.by != "" {
		return d.by
	}
	return r.cfg.Person
}

// New prepares a run of a task against the estate at repo. changed is called
// whenever there is something new to show.
func New(cfg Config, repo, statement string, changed func()) *Run {
	if abs, err := filepath.Abs(repo); err == nil {
		repo = abs
	}
	// A configuration that leaves the estate or the gate out reads the
	// estate on disk and judges with the gate over it: the zero value works.
	if cfg.Estate == nil {
		cfg.Estate = estate.NewLocal()
	}
	if cfg.Gate == nil {
		cfg.Gate = gate.New(cfg.Estate)
	}
	r := &Run{cfg: cfg, repo: repo, statement: statement, agent: map[string][]harness.Event{},
		answer: make(chan decision, 1), changed: changed, cands: map[string]string{}, widened: map[string][]string{}}
	for i := range r.areas {
		r.areas[i] = Idle
	}
	return r
}

// View is a run as it stands, copied so it can be read without holding it.
type View struct {
	Repo, Statement, Slug, Dir string
	Areas                      [7]Status
	Steps                      []Step
	Agent                      map[string][]harness.Event
	Question                   string
	// Asked is how many questions the run has asked, this one among them:
	// what tells a question from the one before when their words are the
	// same, so that a screen answers the question it saw and no other.
	Asked int
	// Reviewed is what the reviewing agent still found in the document the
	// person is asked about, if anything.
	Reviewed string
	Spent    llm.Usage
	Costs    []artifact.Cost
	Finished bool
}

// View returns the run as it stands.
func (r *Run) View() View {
	r.mu.Lock()
	defer r.mu.Unlock()
	agent := map[string][]harness.Event{}
	for k, v := range r.agent {
		agent[k] = slices.Clone(v)
	}
	return View{Repo: r.repo, Statement: r.statement, Slug: r.slug, Dir: r.dir, Areas: r.areas,
		Steps: slices.Clone(r.steps), Agent: agent, Question: r.question, Asked: r.asked, Reviewed: r.reviewLeft.forAuthor(), Spent: r.spent,
		Costs: slices.Clone(r.costs), Finished: r.finished}
}

// Settles names escalations this task is meant to close: where every
// criterion is met, its assurance records them closed, and the ledger counts
// them settled. Called before Start.
func (r *Run) Settles(refs ...string) { r.settles = append(r.settles, refs...) }

// Accept answers the question the run is waiting on, yes.
func (r *Run) Accept() { r.reply(decision{ok: true}) }

// AcceptAs answers the question yes, as by says it was given: "accepted
// with --accept, without reading", which the record then says.
func (r *Run) AcceptAs(by string) { r.reply(decision{ok: true, by: by}) }

// Refuse answers it no, with the ground and what the person wrote on the
// lines of the change, which every agent carrying it again is handed after
// the ground. A refusal is the producer's failure, not a request to try
// again.
func (r *Run) Refuse(ground string, notes []meta.LineNote) {
	r.reply(decision{ground: meta.WithNotes(ground, notes)})
}

func (r *Run) reply(d decision) {
	r.mu.Lock()
	waiting := r.question != ""
	r.mu.Unlock()
	if waiting {
		select {
		case r.answer <- d:
		default:
		}
	}
}

func (r *Run) say(area int, object, format string, args ...any) {
	r.mu.Lock()
	r.steps = append(r.steps, Step{At: time.Now(), Area: area, Object: object, Text: fmt.Sprintf(format, args...)})
	r.mu.Unlock()
	r.changed()
}

func (r *Run) fail(area int, format string, args ...any) error {
	r.mu.Lock()
	r.steps = append(r.steps, Step{At: time.Now(), Area: area, Text: fmt.Sprintf(format, args...), Bad: true})
	r.areas[area] = Failed
	r.mu.Unlock()
	r.changed()
	return fmt.Errorf(format, args...)
}

func (r *Run) set(area int, s Status) {
	r.mu.Lock()
	r.areas[area] = s
	r.mu.Unlock()
	r.changed()
}

func (r *Run) spend(u llm.Usage) {
	r.mu.Lock()
	r.spent = r.spent.Add(u)
	over := r.cfg.BudgetUSD > 0 && r.spent.CostUSD >= r.cfg.BudgetUSD && !r.overspent
	if over {
		r.overspent = true
	}
	stop := r.stopRun
	r.mu.Unlock()
	if over && stop != nil {
		stop() // what runs ends where it stands; Start says why
	}
}

// left is what is left of the change's budget, or 0 where it has none.
func (r *Run) left() float64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cfg.BudgetUSD <= 0 {
		return 0
	}
	return max(0.01, r.cfg.BudgetUSD-r.spent.CostUSD)
}

// cost records what one piece of work consumed, against the area and unit it
// was for: in the change's folder where it has one, and kept until it does.
func (r *Run) cost(c artifact.Cost, u llm.Usage, elapsed time.Duration) {
	c.At = time.Now().Format(time.RFC3339)
	c.Provenance = "derived"
	c.Model = u.Model
	c.Input, c.CacheRead, c.CacheWrite, c.Output, c.CostUSD = u.Input, u.CacheRead, u.CacheWrite, u.Output, u.CostUSD
	c.ElapsedMS = elapsed.Milliseconds()
	r.mu.Lock()
	r.costs = append(r.costs, c)
	dir := r.dir
	pending := append(r.unkept, c)
	r.unkept = nil
	if dir == "" {
		r.unkept = pending
	}
	r.mu.Unlock()
	if dir != "" {
		for _, p := range pending {
			_ = artifact.AppendCost(dir, p)
		}
	}
	r.changed()
}

// keepCosts writes what was recorded before the change had a folder, and
// what was handed before it had one.
func (r *Run) keepCosts() {
	r.mu.Lock()
	pending, dir, texts := r.unkept, r.dir, r.unkeptHanded
	r.unkept, r.unkeptHanded = nil, nil
	r.mu.Unlock()
	for _, p := range pending {
		_ = artifact.AppendCost(dir, p)
	}
	for _, t := range texts {
		writeHanded(dir, t[0], t[1])
	}
}

// HandedDir is where what each agent was handed is kept, one file a
// handover, beside the change.
const HandedDir = "handed"

// handed keeps what one agent was handed — its instructions and its prompt,
// exactly — and says where, for the cost record to cite. Before the change
// has a folder the text waits for one.
func (r *Run) handed(what, system, prompt string) (rel string, tokens int) {
	text := "# Instructions\n\n" + system + "\n\n# Handed\n\n" + prompt
	r.mu.Lock()
	r.handovers++
	rel = fmt.Sprintf("%s/%02d-%s.md", HandedDir, r.handovers, slugRE.ReplaceAllString(strings.ToLower(what), "-"))
	dir := r.dir
	if dir == "" {
		r.unkeptHanded = append(r.unkeptHanded, [2]string{rel, text})
	}
	r.mu.Unlock()
	if dir != "" {
		writeHanded(dir, rel, text)
	}
	return rel, estate.Tokens(system + prompt)
}

func writeHanded(dir, rel, text string) {
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if os.MkdirAll(filepath.Dir(p), 0o755) == nil {
		_ = os.WriteFile(p, []byte(text), 0o644)
	}
}

// ask waits for the person.
func (r *Run) ask(ctx context.Context, area int, question string) (decision, error) {
	// An answer given twice to the question before — a second click — is
	// not an answer to this one.
	select {
	case <-r.answer:
	default:
	}
	r.mu.Lock()
	r.question = question
	r.asked++
	r.areas[area] = Waiting
	r.mu.Unlock()
	r.changed()
	defer func() {
		r.mu.Lock()
		r.question = ""
		if r.areas[area] == Waiting {
			r.areas[area] = Working // answered: the area goes on
		}
		r.mu.Unlock()
		r.changed()
	}()
	select {
	case d := <-r.answer:
		return d, nil
	case <-ctx.Done():
		return decision{}, ctx.Err()
	}
}

// Start carries the task along the path, and returns when it has landed or
// stopped. What stopped it is the last step.
func (r *Run) Start(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if r.cfg.Tape != nil {
		ctx = llm.WithTape(ctx, r.cfg.Tape)
	}
	// What the commands the run starts say is said, as they say it, in the
	// change's console: one file for each area, and each unit's own.
	ctx = console.With(ctx, console.At(func() string {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.dir == "" {
			return ""
		}
		return filepath.Join(r.dir, artifact.ConsoleDir)
	}))
	r.mu.Lock()
	r.stopRun = cancel
	r.mu.Unlock()
	go r.watchStop(ctx, cancel)
	defer func() {
		r.mu.Lock()
		r.finished = true
		dir := r.dir
		r.mu.Unlock()
		if dir != "" {
			_ = os.Remove(filepath.Join(dir, artifact.RunningFile))
		}
		r.changed()
	}()
	if r.from > 0 {
		_ = os.WriteFile(filepath.Join(r.dir, artifact.RunningFile), []byte(fmt.Sprint(os.Getpid())), 0o644)
	}
	if r.reoffer != nil {
		for n := 1; n <= 5; n++ {
			r.set(n, Done)
		}
		r.set(6, Working)
		if err := r.offer(ctx, *r.reoffer, r.reoffer.Commit, ""); err != nil {
			r.halted(6)
			r.stopped(6, err)
			return err
		}
		r.set(6, Done)
		return nil
	}
	// A change starts, and is resumed, from the estate as its origin holds
	// it: what was merged there while a resumed one waited — the fix it
	// waited for, it may be — is under it as under a new one, and the
	// landing lays it on what moved as on any change landed meanwhile.
	r.bringUp(ctx, max(r.from, 1))
	if err := r.ready(ctx); err != nil {
		// Nothing is spent on a run that could not be carried: what is
		// missing is said, and the run is resumed once it is there.
		area := max(r.from, 1)
		err = r.fail(area, "what the run is carried with cannot be used — the environment's to mend, not a model's: %v", err)
		r.halted(area)
		r.stopped(area, err)
		return err
	}
	areas := []func(context.Context) error{r.intent, r.plan, r.admit, r.execute, r.assure, r.landed}
	areaNames := []string{"1 intent", "2 plan", "3 admission", "4 execution", "5 assurance", "6 landing"}
	for i := 0; i < len(areas); i++ {
		if i+1 < r.from {
			r.set(i+1, Done) // carried before, and kept: the change is reopened after it
			continue
		}
		err := areas[i](console.As(ctx, areaNames[i]))
		var sb *sentBack
		if errors.As(err, &sb) && !r.back[sb.area] {
			// A later step cannot build on what an earlier one decided: the
			// change goes back to that step, once, with why, and what the
			// areas from it on wrote is kept under superseded/.
			if err = r.sendBack(sb); err == nil {
				i = sb.area - 2 // that area, next
				continue
			}
		}
		var rf *refused
		if errors.As(err, &rf) {
			// The person did not affirm the finished change: it is carried
			// again from admission with what they said, and what the areas
			// from admission on wrote is kept under superseded/.
			if err = r.mendFrom(rf); err == nil {
				i = 1 // the admission, next
				continue
			}
		}
		var h *holds
		if errors.As(err, &h) {
			// Nothing to change: the change is closed saying why, and that
			// is an answer, not a failure — unless the tests miss what was
			// meant, which reopening it says.
			_ = r.record("closed", r.id("INT"), "nothing to change: what was asked holds already — "+h.Error()+"; if it does not, reopen it saying what the tests miss")
			r.say(i+1, r.id("INT"), "what was asked holds already: %s", h.Error())
			r.set(i+1, Done)
			return ErrHolds
		}
		r.mu.Lock()
		overspent, spent := r.overspent, r.spent.CostUSD
		r.mu.Unlock()
		if overspent {
			err = fmt.Errorf("the change spent its budget of $%.2f ($%.2f): a change that does not fit it is a sign something is wrong — its record says where the money went; resumed, it is given the budget again", r.cfg.BudgetUSD, spent)
			r.say(i+1, r.id("INT"), "%v", err)
		}
		if err != nil {
			err = stopCause(ctx, err)
			r.halted(i + 1)
			r.stopped(i+1, err)
			return err
		}
	}
	return nil
}

// ErrKept is why a run stops when the service carrying it ends and keeps
// it: the next service carries it on, and no one need resume it.
var ErrKept = errors.New("the service stopped and kept the run; the next carries it on from here")

// stopCause is why a run whose context ended stopped, where whoever ended
// it said: not a bare "context canceled".
func stopCause(ctx context.Context, err error) error {
	if errors.Is(err, context.Canceled) {
		if c := context.Cause(ctx); c != nil && !errors.Is(c, context.Canceled) {
			return c
		}
	}
	return err
}

// halted marks the area a run ended in, short of its end, as stopped:
// whatever it was doing when it was stopped or failed, it does no longer,
// and is never shown at work.
func (r *Run) halted(area int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s := r.areas[area]; s == Working || s == Waiting {
		r.areas[area] = Failed
	}
}

// ErrHolds is a run that found what was asked true already: its tests
// pass on the estate as it stood. The change is closed
// saying so; nothing was changed.
var ErrHolds = errors.New("what was asked holds already; nothing was changed")

// StopFile asks the run carrying a change to stop, from wherever the run
// was started: it says who asked.
const StopFile = ".stop"

// Stop asks the run carrying the change in dir to stop; the run stops as
// soon as it looks — its bounds' StopLooked — between steps, and its record
// says who stopped it and in which area. Resume
// carries it on from there.
func Stop(dir, person string) error {
	if !artifact.Running(dir) {
		return errors.New("nothing is carrying the change now")
	}
	return os.WriteFile(filepath.Join(dir, StopFile), []byte(person), 0o644)
}

// mendNote begins the crossing that carries a change again with what the
// person said; testsNote, with what the reviewer of a change unit's tests
// found. A run resumed before it was admitted again reads either back.
const (
	mendNote  = "carried again: the person did not affirm the change: "
	testsNote = "carried again: " + testsReviewer + " found them wrong: "
)

// testsReviewer is who holds the tests a change unit wrote with its code to
// the criteria.
const testsReviewer = "the reviewer of the tests, who wrote neither them nor the code,"

// mendFrom carries the change again from admission, with what the person
// said when they did not affirm it.
func (r *Run) mendFrom(rf *refused) error {
	r.refusals++
	if err := supersedeFrom(r.dir, 3); err != nil {
		return err
	}
	note, who := mendNote, r.cfg.Person
	if rf.by != "" {
		note, who = testsNote, rf.by
	}
	_ = r.record("execution", r.id("SPEC"), note+rf.why)
	r.say(5, r.id("SPEC"), "carried again from admission, with what %s said", who)
	r.from, r.mend, r.mendBy, r.cands, r.leftBy = 3, rf.why, rf.by, map[string]string{}, nil
	for n := 3; n <= 6; n++ {
		r.set(n, Idle)
	}
	return nil
}

// sendBack carries the change again from the area sb names, which is
// handed what it decided before and why a later step could not build on it.
func (r *Run) sendBack(sb *sentBack) error {
	if r.back == nil {
		r.back = map[int]bool{}
	}
	r.back[sb.area] = true
	var stage, reopened string
	switch sb.area {
	case 1:
		stage = "specification"
		reopened = "\n\n# Your previous specification\n\n" + r.specText() +
			"\n# What could not be built from it\n\n" + sb.why +
			"\n\nWrite the specification again, whole. Decide again exactly what this shows cannot be built as written — " +
			"an existing name, as the estate declares it; a behaviour, as the estate can give it — and leave the rest as it was."
	case 2:
		stage = "plan"
		reopened = "\n\n# The plan before could not be carried out\n\n" + sb.unit + ": " + sb.why +
			"\n\nPlan again, whole, so that no unit is asked for what cannot be done: what a unit relies on must exist or be provided by an earlier unit, and what it must change must be in its scope."
	default:
		return fmt.Errorf("a change is sent back to its specification (1) or its plan (2), not area %d", sb.area)
	}
	if err := supersedeFrom(r.dir, sb.area); err != nil {
		return err
	}
	_ = r.record(stage, r.id("SPEC"), "sent back: "+sb.Error())
	r.say(sb.area, sb.unit, "sent back to area %d: %s", sb.area, sb.why)
	// A specification sent back is written again, even in a run that was
	// resumed with the one written before.
	r.from, r.reopened, r.units, r.cands, r.leftBy, r.resumed = sb.area, reopened, nil, map[string]string{}, nil, false
	for n := sb.area; n <= 6; n++ {
		r.set(n, Idle)
	}
	return nil
}

// stopped records that the run stopped in an area, and why — unless a
// person stopping it said so already — so that the record of a change that
// stopped says where and why, and not only how far it got.
func (r *Run) stopped(area int, err error) {
	r.mu.Lock()
	dir := r.dir
	r.mu.Unlock()
	if dir == "" {
		return
	}
	if rec, _ := artifact.ReadRecord(dir); len(rec) > 0 && rec[len(rec)-1].Stage == "stopped" {
		return
	}
	_ = r.recordStop(area, fmt.Sprintf("stopped in area %d: %v; it can be resumed from where it stopped", area, err))
}

// recordStop records that the run stopped in area, with why, and keeps
// beside the change what the checks it stopped on said, if it did.
func (r *Run) recordStop(area int, note string) error {
	r.mu.Lock()
	checked := r.checked
	r.mu.Unlock()
	if err := artifact.KeepChecks(r.dir, checked); err != nil {
		return err
	}
	return artifact.Record{Name: r.slug, Dir: r.dir}.Append(artifact.Crossing{At: today(), Stage: "stopped", Object: r.id("INT"), Note: note, Area: area})
}

// at is the area the run is at work in or waiting in now; 0 between
// areas.
func (r *Run) at() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	for n := 1; n <= 6; n++ {
		if s := r.areas[n]; s == Working || s == Waiting {
			return n
		}
	}
	return 0
}

// watchStop stops the run when asked to through StopFile.
func (r *Run) watchStop(ctx context.Context, cancel context.CancelFunc) {
	t := time.NewTicker(r.cfg.Bounds.Flow.Filled().StopLooked.D())
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		r.mu.Lock()
		dir := r.dir
		r.mu.Unlock()
		if dir == "" {
			continue
		}
		who, err := os.ReadFile(filepath.Join(dir, StopFile))
		if err != nil {
			continue
		}
		_ = os.Remove(filepath.Join(dir, StopFile))
		_ = r.recordStop(r.at(), "stopped by "+strings.TrimSpace(string(who))+"; it can be resumed from where it stopped")
		cancel()
		return
	}
}

func today() string { return time.Now().Format("2006-01-02") }

var intentID = regexp.MustCompile(`\bINT-(\d{3})\b`)

// nextNumber is one more than the highest intent number any change of this
// estate carries.
func nextNumber(repo string) int {
	// Runs started side by side would each see the same highest number; a
	// number is taken by creating its reservation, which only one can do.
	dir := filepath.Join(repo, "changes")
	_ = os.MkdirAll(dir, 0o755)
	for n := highestNumber(repo) + 1; ; n++ {
		f, err := os.OpenFile(filepath.Join(dir, fmt.Sprintf(".taken-%03d", n)), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			f.Close()
			return n
		}
		if !os.IsExist(err) {
			return n
		}
	}
}

// highestNumber is the largest intent number any change here has used or
// reserved.
func highestNumber(repo string) int {
	n := 0
	taken, _ := filepath.Glob(filepath.Join(repo, "changes", ".taken-*"))
	for _, t := range taken {
		if v, err := strconv.Atoi(strings.TrimPrefix(filepath.Base(t), ".taken-")); err == nil && v > n {
			n = v
		}
	}
	entries, _ := os.ReadDir(filepath.Join(repo, "changes"))
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(repo, "changes", e.Name(), "00-intent.md"))
		if err != nil {
			continue
		}
		for _, m := range intentID.FindAllStringSubmatch(string(b), -1) {
			if v, _ := strconv.Atoi(m[1]); v > n {
				n = v
			}
		}
	}
	return n
}

func (r *Run) id(prefix string, parts ...int) string {
	s := fmt.Sprintf("%s-%03d", prefix, r.n)
	for _, p := range parts {
		s += fmt.Sprintf("-%02d", p)
	}
	return s
}

// check runs the gate over the change as it stands, at the boundary of an
// area. A rule judging a later area's output is not asked yet: an evidence
// plan is owed at admission, and its absence before then is not a failure.
func (r *Run) check(ctx context.Context, area int) (gate.Report, error) {
	c, err := artifact.Load(r.dir)
	if err != nil {
		r.mu.Lock()
		r.steps = append(r.steps, Step{At: time.Now(), Area: area, Text: "gate: the change could not be read: " + err.Error(), Bad: true})
		r.mu.Unlock()
		r.changed()
		return gate.Report{}, err
	}
	full := r.cfg.Gate.Check(ctx, c)
	rep := gate.Report{Change: full.Change}
	for _, f := range full.Findings {
		if owner, ok := gate.AreaOf(f.Rule); ok && owner > area && f.Severity == gate.Fail {
			continue
		}
		rep.Findings = append(rep.Findings, f)
	}
	for _, f := range rep.Findings {
		r.mu.Lock()
		r.steps = append(r.steps, Step{At: time.Now(), Area: area, Text: "gate: " + f.String(), Bad: f.Severity == gate.Fail})
		r.mu.Unlock()
	}
	if rep.Passed() {
		r.say(area, "", "gate: the boundary holds")
	}
	r.changed()
	return rep, nil
}

func (r *Run) record(stage, object, note string) error {
	return artifact.Record{Name: r.slug, Dir: r.dir}.Append(artifact.Crossing{At: today(), Stage: stage, Object: object, Note: note})
}

func joinIDs(ids []string) string { return strings.Join(ids, ", ") }
