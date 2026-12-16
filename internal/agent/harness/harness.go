// Package harness carries out one unit of work with an agent, in a
// workspace apart from the live tree, and reports every step it took.
//
// The harness is what stands between a model and the estate: it decides
// what the agent may touch, how much it may spend, when it has gone round in
// circles, and what it leaves behind. The agent proposes; nothing here
// applies anything to the live tree — a candidate is the files that changed
// in the workspace, and landing is someone else's work.
package harness

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"time"

	"github.com/igannytskyi/iflow/internal/agent/llm"
)

// Task is one unit of work, as the executor receives it.
type Task struct {
	// Workspace is the directory the agent works in: the intent's worktree
	// or a copy of the estate, never the estate itself.
	Workspace string
	// Goal is what the unit must achieve, in the vocabulary of the intent.
	Goal string
	// Scope lists the paths the unit may change. Anything else changed is
	// reported, and refused at the boundary.
	Scope []string
	// Context is what the estate says about the scope: the code and what it
	// touches.
	Context string
	// Check is a command the agent may run to see where it stands — the
	// estate's own tests. It is not what judges the unit.
	Check []string
	// First, where given, is run before Check — the change's own tests,
	// seconds where the whole check takes minutes — and while it fails it
	// is what the check says; Check runs only once it passes. It is asked
	// for as each check begins: the agent writes those tests as it works.
	First func() []string
	// CheckTime, where given, bounds one run of Check in place of the
	// bounds' CheckTime: the whole suite of an estate takes longer than a
	// build or the change's own tests.
	CheckTime time.Duration
	// Judge, where given, decides whether the check's outcome is acceptable
	// in place of its exit status, and says why not: what failed before the
	// unit's edits is not the unit's.
	Judge func(passed bool, output string) (ok bool, why string)
	// Libraries are folders of libraries' source the agent may read, as a
	// person reads a library rather than guess its interface.
	Libraries []string
	// Keep, where given, says why a file as a write left it — nil where it
	// was deleted — takes out what the unit may not: the tests that judge
	// the criteria. Such a write is undone and refused, whoever made it.
	Keep func(rel string, content []byte) string
	// Graph, where given, answers from the estate's model of its code where
	// a name is defined and who calls it — what an agent would otherwise
	// search the text for, and miss.
	Graph Graph
	// Quick, where given, is the fast check of the files named — whether
	// they build — run after every write or edit, so that the agent sees
	// a mistake one step after it makes it, not at the next whole check.
	Quick func(files []string) []string
	// Diagnose, where given, is asked before Quick: what a language server
	// finds wrong with the files named as they stand — whether they hold
	// an error, and the errors, as a compiler writes its faults. Where it
	// fails, Quick answers instead.
	Diagnose func(ctx context.Context, files []string) (ok bool, said string, err error)
	// Focus, where given, runs the tests matching a pattern under a path,
	// saying of each whether it passed: what the agent runs to see which
	// test fails, and why.
	Focus func(pattern, path string) []string
	// Tests is the tests the unit must pass, by name: those its agent may
	// hold wrong.
	Tests []string
	// HoldTests, where given, is asked when the tests a unit writes are
	// written, before the code they judge is: whether they judge what
	// their criteria state and fail on the estate as it stood — asked by a
	// loop's agent when it says so (tests_written), and of a one-shot's
	// answer once its files are written. Until they stand, or what they
	// judge is found to hold already, the agent is not done.
	HoldTests func(ctx context.Context) Held
	// Held, where given, is the Context without the files the unit may
	// change: handed whole in every turn, those files beside it as they
	// stand, so that the agent never reads again what it was handed.
	Held string
	// Widen, where given, is asked when the agent writes a file outside
	// Scope: "" grants it, which the result then says; anything else is
	// why not, which the agent is told.
	Widen func(path string) (why string)
	// Resumed is whether the workspace holds what an agent before this one
	// had written of the unit when it was cut off from outside.
	Resumed bool
	// BudgetUSD and MaxSteps bound the run; a run that reaches either stops
	// with what it has and says which it reached.
	BudgetUSD float64
	MaxSteps  int
	// MaxRead, when set, bounds the tokens the agent reads, all its turns
	// together; unbounded when zero, the run then bounded by its budget and
	// its steps.
	MaxRead int
}

// Held is how a unit's tests stood when they were held to their criteria.
type Held struct {
	// Stand is whether they judge what their criteria state, and fail on
	// the estate as it stood.
	Stand bool
	// Already is whether they pass on the estate as it stood: what they
	// judge holds already, and no code is to be written for it.
	Already bool
	// Why is what to mend, where they neither stand nor find it held.
	Why string
}

// Kind says what a step was.
type Kind string

// The kinds of step a run reports.
const (
	Said    Kind = "said"    // the agent wrote text
	Called  Kind = "called"  // the agent called a tool
	Got     Kind = "got"     // a tool answered
	Refused Kind = "refused" // the harness refused a call
	Spent   Kind = "spent"   // a running account of cost
	Ended   Kind = "ended"   // the run ended
)

// Event is one step of a run. Usage is what the model turn that produced the
// step cost, carried on the first step of that turn, or on a Spent event
// where the turn produced no step; an Ended event carries the run's total.
type Event struct {
	At     time.Time `json:"at"`
	Kind   Kind      `json:"kind"`
	Tool   string    `json:"tool,omitempty"`
	Detail string    `json:"detail,omitempty"`
	Usage  llm.Usage `json:"usage,omitzero"`
}

// Terminal states, as execution records them.
const (
	Candidate       = "candidate"
	Terminated      = "terminated"
	Exhausted       = "exhausted"
	FailedSubstrate = "failed-substrate"
	FailedTask      = "failed-task"
	Cancelled       = "cancelled"
)

// Result is how a run ended, and what it took.
type Result struct {
	Terminal string
	Summary  string
	// Cannot, where set, is why the agent said the unit cannot be done as it
	// is asked; Blames, the files it named as the cause, or the files outside
	// the unit's scope the check failed in.
	Cannot string
	Blames []string
	// BlamedTests is the tests the agent holds wrong, by name: each one of
	// the tests it was to pass.
	BlamedTests []string
	// Widened is the files outside its scope the agent was given, as it
	// wrote them.
	Widened []string
	Steps   int
	Turns   int
	Usage   llm.Usage
	Elapsed time.Duration
}

// Executor carries out a task. Run returns when the task has ended, and
// calls emit for every step on the way, in order.
type Executor interface {
	Name() string
	Version() string
	Run(ctx context.Context, t Task, emit func(Event)) (Result, error)
}

// TraceFile is where a run's steps are kept beside its candidate.
const TraceFile = "trace.jsonl"

// WriteTrace keeps a run's steps, one JSON object a line.
func WriteTrace(path string, events []Event) error {
	var b []byte
	for _, e := range events {
		line, err := json.Marshal(e)
		if err != nil {
			return err
		}
		b = append(append(b, line...), '\n')
	}
	return os.WriteFile(path, b, 0o644)
}

// ReadTrace reads the steps a run kept.
func ReadTrace(path string) ([]Event, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out []Event
	for line := range strings.SplitSeq(strings.TrimSpace(string(b)), "\n") {
		if line == "" {
			continue
		}
		var e Event
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			return out, err
		}
		out = append(out, e)
	}
	return out, nil
}

// Graph is the estate's model of its code, asked by name: each answer is
// lines a person could read, file:line first.
type Graph interface {
	Defined(name string) (string, error)
	Callers(name string) (string, error)
}

// guarded makes a write of the file rel, at abs, and holds what it left to
// keep: a write that took out what must be kept is undone — the file put
// back as it was, or taken away where it was not there — and refused.
func guarded(keep func(rel string, content []byte) string, rel, abs string, write func() error) error {
	if keep == nil {
		return write()
	}
	was, readErr := os.ReadFile(abs)
	if err := write(); err != nil {
		return err
	}
	now, err := os.ReadFile(abs)
	if err != nil {
		now = nil
	}
	why := keep(rel, now)
	if why == "" {
		return nil
	}
	if readErr == nil {
		_ = os.WriteFile(abs, was, 0o644)
	} else {
		_ = os.Remove(abs)
	}
	return errRefused{why}
}

// Line is the event as a person following the agent reads it, one line:
// what it said, what it called and how that answered; "" for what says
// nothing to them — what it cost.
func (e Event) Line() string {
	switch e.Kind {
	case Said:
		return e.Detail
	case Called:
		return "› " + e.Tool + " " + e.Detail
	case Got:
		return "  ← " + e.Detail
	case Refused:
		return "  ✗ refused: " + e.Detail
	case Ended:
		return "— ended: " + e.Detail
	}
	return ""
}
