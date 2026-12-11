// Package protocol is how a screen speaks to the service that carries
// runs: JSON-RPC 2.0, one message a line, over a Unix socket. Every message
// has a type here; nothing crosses as text to be read for meaning.
//
// A screen calls methods — to start, answer, stop and watch runs — and the
// service sends it, unasked, what changed in the runs it watches. Version
// is raised whenever a message changes in a way an older side would
// misread; the two sides compare it first, at initialize.
package protocol

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/igannytskyi/iflow/internal/method/meta"
	"github.com/igannytskyi/iflow/internal/tuning"
)

// Version is the version of the protocol this side speaks. A service
// answers initialize and shutdown in every version, whatever the screen's,
// so that a screen newer than the service can always replace it.
const Version = 10

// The methods a screen calls.
const (
	Initialize = "initialize" // InitializeParams → InitializeResult
	Runs       = "runs"       // nothing → []RunSummary
	Start      = "run.start"  // StartParams → RunRef
	Resume     = "run.resume" // ResumeParams → RunRef
	Reopen     = "run.reopen" // ReopenParams → RunRef
	Answer     = "run.answer" // AnswerParams → nothing
	Stop       = "run.stop"   // RunRef → nothing
	Watch      = "run.watch"  // RunRef → nothing; Changed follows
	Unwatch    = "run.unwatch"
	Projects   = "projects"         // ProjectsParams → []Project
	Record     = "change.record"    // ChangeRef → []Crossing
	Get        = "change.get"       // ChangeRef → ChangeDoc
	Halt       = "change.stop"      // ChangeRef → nothing; stops the run carrying it, wherever it was started
	Close      = "change.close"     // CloseParams → nothing
	Settle     = "change.settle"    // SettleParams → nothing
	Describe   = "change.describe"  // ChangeRef → nothing, once its specification is written
	Check      = "change.check"     // ChangeRef → Report: what the gate finds in it
	Estate     = "estate.facts"     // ProjectRef → EstateFacts
	Framework  = "framework.state"  // ProjectRef → FrameworkState
	Verify     = "framework.verify" // ProjectRef → nothing, once its arbiters have run; an error says they failed
	Chosen     = "models.choice"    // nothing → Choice
	Standings  = "changes.status"   // StatusParams → []Standing
	Trace      = "unit.trace"       // TraceParams → []Event
	Diff       = "unit.diff"        // TraceParams → []FileDiff
	Ask        = "chat.ask"         // AskParams → nothing; ChatChanged follows for who watches
	Listen     = "chat.watch"       // ChatRef → nothing; ChatChanged follows
	Shutdown   = "service.shutdown" // ShutdownParams → ShutdownResult; the service then ends

	// What a screen elsewhere reads of a project, which it keeps a copy of.
	Files      = "project.files"  // FilesParams → ProjectFiles: its changes' files, unless as they were
	Read       = "project.read"   // ReadParams → []FileData
	Add        = "project.add"    // AddParams → Project: a folder on the service's machine, or a repository cloned there
	Forget     = "project.forget" // ProjectRef → nothing: no longer among the person's projects; its folder stays
	Repos      = "github.repos"   // nothing → []Repository: what the service's GitHub token reaches, to add as a project
	ChangeDiff = "change.diff"    // ChangeRef → []FileDiff: what the change did, whole
	Edit       = "change.edit"    // EditParams → nothing: the change described, edited by its person before acceptance
)

// ChatChanged is what the service sends a screen watching a conversation,
// whenever it moves: a ChatState.
const ChatChanged = "chat.changed"

// Changed is what the service sends a screen watching a run, whenever the
// run moves: a RunDelta.
const Changed = "run.changed"

// InitializeParams is who calls, and in which version.
type InitializeParams struct {
	Version int    `json:"version"`
	Client  string `json:"client"`
}

// InitializeResult is the service's version, and who it is: the program it
// runs, by the hash of its executable and when that was built, its process,
// since when, and how many runs it carries.
type InitializeResult struct {
	Version int       `json:"version"`
	Server  string    `json:"server"`
	Build   string    `json:"build,omitempty"`
	BuiltAt time.Time `json:"built_at,omitzero"`
	PID     int       `json:"pid,omitempty"`
	Since   time.Time `json:"since,omitzero"`
	Running int       `json:"running"`
	// Working is how many of them are at work now, not waiting on the
	// person: what a restart would cut in the middle of what it does.
	Working int `json:"working,omitempty"`
	// Unkept is how many of the runs it carries would be lost to its
	// replacement: varied runs, the bench's, which are not carried on.
	Unkept int `json:"unkept,omitempty"`
}

// ShutdownParams asks the service to end: Keep, to stop the runs it
// carries where a run can be carried on from — and carry them on when the
// next service starts.
type ShutdownParams struct {
	Keep bool `json:"keep"`
}

// ShutdownResult is the runs the service stopped, by their folders or, for
// a run that has none yet, its project and its statement.
type ShutdownResult struct {
	Kept []Kept `json:"kept"`
}

// Kept is a run stopped to be carried on by the next service.
type Kept struct {
	Dir       string `json:"dir,omitempty"`
	Project   string `json:"project,omitempty"`
	Statement string `json:"statement,omitempty"`
}

// StartParams starts a task on a project: the estate's folder, the
// sentence, and the escalations it is meant to close.
type StartParams struct {
	Project   string   `json:"project"`
	Statement string   `json:"statement"`
	Settles   []string `json:"settles,omitempty"`
	// Vary, where given, is what this run alone is carried with, unlike
	// the person's settings: what the bench measures.
	Vary *RunVary `json:"vary,omitempty"`
}

// RunVary is what a run is carried with, unlike the person's settings —
// each left empty stands as they set it. A role's model is named as the
// models' file names one, provider:model.
type RunVary struct {
	Author   string `json:"author,omitempty"`
	Reviewer string `json:"reviewer,omitempty"`
	Planner  string `json:"planner,omitempty"`
	// Executor asks each unit once; Stronger is the agent with tools that
	// takes what that cannot carry.
	Executor string `json:"executor,omitempty"`
	Stronger string `json:"stronger,omitempty"`
	// Review is how many rounds a specification and a plan are reviewed;
	// Attempts how many answers a unit's one question is given.
	Review   int `json:"review,omitempty"`
	Attempts int `json:"attempts,omitempty"`
	// Pack is the most one agent is handed, in tokens.
	Pack int `json:"pack,omitempty"`
	// Division is "one", where a change that fits one agent is one unit
	// derived from its specification — the default — "units", where the
	// planner divides it, or "whole": one unit, planned, whatever its size.
	Division string `json:"division,omitempty"`
	// Repeat is how often the landing repeats the tests: "once" or "twice".
	Repeat string `json:"repeat,omitempty"`
	// Spec is the form the specification is written in: "short" or "full".
	Spec string `json:"spec,omitempty"`
	// Record is a file every answer of a model is recorded to; Replay one
	// every answer is replayed from, no model asked.
	Record string `json:"record,omitempty"`
	Replay string `json:"replay,omitempty"`
}

// ResumeParams carries a stopped change on from where it stopped.
type ResumeParams struct {
	Dir     string   `json:"dir"`
	Settles []string `json:"settles,omitempty"`
}

// ReopenParams carries a change again from its specification (1) or its
// plan (2), with what the person says is to change.
type ReopenParams struct {
	Dir     string   `json:"dir"`
	From    int      `json:"from"`
	Notes   string   `json:"notes"`
	Settles []string `json:"settles,omitempty"`
}

// AnswerParams answers the question a run waits on: accepted, or refused
// with why.
type AnswerParams struct {
	Run    string `json:"run"`
	Accept bool   `json:"accept"`
	Why    string `json:"why,omitempty"`
	// Notes is what the person wrote on the lines of the change, sent
	// back with Why.
	Notes []meta.LineNote `json:"notes,omitempty"`
	// By is who answered, and how, where not the person reading the
	// change: what the record then says.
	By string `json:"by,omitempty"`
}

// RunRef names a run the service carries.
type RunRef struct {
	Run string `json:"run"`
}

// RunSummary is a run in a line.
type RunSummary struct {
	Run       string `json:"run"`
	Project   string `json:"project"`
	Statement string `json:"statement"`
	Dir       string `json:"dir,omitempty"`
	Question  string `json:"question,omitempty"`
	Finished  bool   `json:"finished"`
	Error     string `json:"error,omitempty"`
}

// Status is how an area of the path stands.
type Status string

// The states an area passes through, as the flow names them.
const (
	Idle    Status = "idle"
	Working Status = "working"
	Waiting Status = "waiting for you"
	Done    Status = "done"
	Failed  Status = "stopped"
)

// Step is one thing that happened in a run.
type Step struct {
	At     time.Time `json:"at"`
	Area   int       `json:"area"`
	Text   string    `json:"text"`
	Object string    `json:"object,omitempty"`
	Bad    bool      `json:"bad,omitempty"`
}

// Event is one thing an agent did.
type Event struct {
	At     time.Time `json:"at"`
	Kind   EventKind `json:"kind"`
	Tool   string    `json:"tool,omitempty"`
	Detail string    `json:"detail,omitempty"`
	// Usage is what the model turn that produced it cost, where one did.
	Usage Usage `json:"usage,omitzero"`
}

// EventKind is what kind of thing an agent did.
type EventKind string

// The kinds of event, as the harness names them.
const (
	KindSaid    EventKind = "said"    // the agent wrote text
	KindCalled  EventKind = "called"  // the agent called a tool
	KindGot     EventKind = "got"     // a tool answered
	KindRefused EventKind = "refused" // the harness refused a call
	KindSpent   EventKind = "spent"   // a running account of cost
	KindEnded   EventKind = "ended"   // the run ended
)

// Usage is what was spent, and on which model.
type Usage struct {
	Model      string  `json:"model,omitempty"`
	Input      int     `json:"input"`
	CacheRead  int     `json:"cache_read"`
	CacheWrite int     `json:"cache_write"`
	Output     int     `json:"output"`
	CostUSD    float64 `json:"cost_usd"`
}

// In is every token the model was given, from cache or not.
func (u Usage) In() int { return u.Input + u.CacheRead + u.CacheWrite }

// Zero reports whether nothing was spent.
func (u Usage) Zero() bool { return u.In() == 0 && u.Output == 0 && u.CostUSD == 0 }

// The names the four token figures of a run are shown under, where both the
// window and the command line read them, so that the command line is built
// without the window.
const (
	TokensFresh      = "fresh input"
	TokensCacheRead  = "cache read"
	TokensCacheWrite = "cache write"
	TokensOut        = "output"
	// TokensRead labels the total: every turn's read, fresh, cached and
	// written to cache, and what came out.
	TokensRead = "tokens read across the task's turns"
)

// SpentLine is what a run spent, the four token figures apart under the
// names the window uses, and their total.
func (u Usage) SpentLine() string {
	return fmt.Sprintf("%s %d · %s %d · %s %d · %s %d · %s %d",
		TokensFresh, u.Input,
		TokensCacheRead, u.CacheRead,
		TokensCacheWrite, u.CacheWrite,
		TokensOut, u.Output,
		TokensRead, u.In()+u.Output)
}

// RunDelta is what moved in a run since the screen was last told: the
// steps from StepsFrom on, each unit's agent events from AgentFrom on, and
// the rest as it stands now. A screen holds what it was told and appends.
type RunDelta struct {
	Run       string             `json:"run"`
	Project   string             `json:"project"`
	Statement string             `json:"statement"`
	Slug      string             `json:"slug,omitempty"`
	Dir       string             `json:"dir,omitempty"`
	Areas     [7]Status          `json:"areas"`
	StepsFrom int                `json:"steps_from"`
	Steps     []Step             `json:"steps,omitempty"`
	AgentFrom map[string]int     `json:"agent_from,omitempty"`
	Agent     map[string][]Event `json:"agent,omitempty"`
	Question  string             `json:"question,omitempty"`
	// Asked is how many questions the run has asked, this one among them:
	// what tells a question from the one before when their words are the
	// same.
	Asked    int     `json:"asked,omitempty"`
	Reviewed string  `json:"reviewed,omitempty"`
	Spent    Usage   `json:"spent"`
	Finished bool    `json:"finished"`
	Outcome  Outcome `json:"outcome,omitempty"`
	Error    string  `json:"error,omitempty"`
}

// Outcome is how a finished run ended.
type Outcome string

// The ways a run ends.
const (
	EndLanded  Outcome = "landed"  // the change landed
	EndHolds   Outcome = "holds"   // what was asked holds already; nothing changed
	EndStopped Outcome = "stopped" // stopped, by a person or by the service ending; it can be carried on
	EndFailed  Outcome = "failed"  // it could not go on; Error says why
)

// Message is one JSON-RPC 2.0 message: a call (Method and ID), a
// notification (Method alone), or an answer (ID, and Result or Error).
type Message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      *int64          `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *Error          `json:"error,omitempty"`
}

// Error is a call that could not be answered.
type Error struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Message }

// The codes of JSON-RPC 2.0, and the service's own.
const (
	ParseError     = -32700
	InvalidRequest = -32600
	MethodNotFound = -32601
	InvalidParams  = -32602
	InternalError  = -32603
	// Refused is a call understood and refused: a version not spoken, a run
	// not known, a question not asked.
	Refused = -32000
)

// Project is a project the person works on, and its changes, newest first.
type Project struct {
	Path    string   `json:"path"`
	Name    string   `json:"name"`
	Changes []Change `json:"changes"`
}

// Change is a change carried on a project, as its folder says it stands.
type Change struct {
	Dir       string `json:"dir"`
	Name      string `json:"name"`
	Statement string `json:"statement"`
	// Reached is the last area that wrote into it, 0 to 6.
	Reached int `json:"reached"`
	// Stopped is the area the run was in when it stopped, where its
	// record says; 0 otherwise.
	Stopped  int         `json:"stopped,omitempty"`
	State    ChangeState `json:"state"`
	Modified time.Time   `json:"modified"`
}

// ChangeState is how a change stands.
type ChangeState string

// The ways a change can stand.
const (
	Carried ChangeState = "working" // a run carries it now, here or elsewhere
	Landed  ChangeState = "landed"
	Closed  ChangeState = "closed"
	Stopped ChangeState = "stopped"
)

// ChangeRef names a change by its folder.
type ChangeRef struct {
	Dir string `json:"dir"`
}

// ProjectRef names a project by its folder.
type ProjectRef struct {
	Project string `json:"project"`
}

// Severity is how much a finding of the gate weighs.
type Severity string

// The weights of a finding.
const (
	Fail Severity = "fail" // a rule broken: the change does not pass
	Note Severity = "note" // something the gate could not ask, or an obligation the change predates
)

// Finding is one thing the gate found in a change.
type Finding struct {
	Rule     string   `json:"rule"`
	Severity Severity `json:"severity"`
	Message  string   `json:"message"`
}

// Report is everything the gate found in one change.
type Report struct {
	Findings []Finding `json:"findings,omitempty"`
}

// Problems is the failures, in the order they were found.
func (r Report) Problems() []Finding { return r.only(Fail) }

// Notes is the notes, in the order they were found.
func (r Report) Notes() []Finding { return r.only(Note) }

// Passed reports whether nothing failed.
func (r Report) Passed() bool { return len(r.Problems()) == 0 }

func (r Report) only(s Severity) []Finding {
	var out []Finding
	for _, f := range r.Findings {
		if f.Severity == s {
			out = append(out, f)
		}
	}
	return out
}

// EstateFacts is what the estate model says of a project as a whole: area
// 7, and what area 10 has learned into it.
type EstateFacts struct {
	Files     int       `json:"files"`
	Names     int       `json:"names"`
	Refs      int       `json:"refs"`
	IndexedAt time.Time `json:"indexed_at,omitzero"`
	// Unwatched is how many regions no test watches.
	Unwatched   int          `json:"unwatched"`
	Regions     []Region     `json:"regions,omitempty"`
	Sources     []SourceFile `json:"sources,omitempty"`
	Corrections []Correction `json:"corrections,omitempty"`
}

// Region is a directory holding code, and whether any test names what it
// defines.
type Region struct {
	Path       string  `json:"path"`
	Symbols    int     `json:"symbols"`
	Named      int     `json:"named"`
	Share      float64 `json:"share"`
	TestGround bool    `json:"test_ground,omitempty"`
	Verdict    string  `json:"verdict"`
}

// SourceFile is a source file and the names it defines: what an author is
// shown instead of the code.
type SourceFile struct {
	Path    string   `json:"path"`
	Defines []string `json:"defines,omitempty"`
}

// Correction is an edge a landing taught that reading did not find.
type Correction struct {
	At   string   `json:"at"`
	From []string `json:"from"`
	To   []string `json:"to"`
	Why  string   `json:"why"`
}

// FrameworkState says whether a project is the framework the service
// judges by, and if so whether its own arbiters have passed against it as
// it is now (R22).
type FrameworkState struct {
	Framework bool `json:"framework"`
	Verified  bool `json:"verified"`
}

// StatusParams names the folder whose changes are to be stood at a glance.
type StatusParams struct {
	Where string `json:"where"`
}

// Standing is one change at a glance: how far it got, and what holds it.
type Standing struct {
	Name      string `json:"name"`
	Reached   string `json:"reached"`
	Problems  int    `json:"problems"`
	Held      int    `json:"held"`
	Waiting   int    `json:"waiting"`
	Undecided int    `json:"undecided"`
	Owed      int    `json:"owed"`
}

// Choice is what a run started now would be carried with, as the
// person's settings make it: the author's model, what one change may spend,
// who accepts the criteria, and what is wrong with the choice of models,
// if anything — a role whose model cannot be had is done by Claude Code.
type Choice struct {
	Author    string  `json:"author"`
	BudgetUSD float64 `json:"budget_usd"`
	Person    string  `json:"person"`
	Problems  string  `json:"problems,omitempty"`
	// Tuning is the bounds the person changed; the rest are their
	// defaults.
	Tuning tuning.Set `json:"tuning,omitzero"`
}

// CloseParams closes a change that will not be finished, and says why:
// nothing it made enters the estate, and nothing it wrote is deleted.
type CloseParams struct {
	Dir string `json:"dir"`
	Why string `json:"why"`
}

// SettleParams settles an escalation of a change by the person's decision,
// which the project keeps with its others.
type SettleParams struct {
	Dir      string `json:"dir"`
	Ref      string `json:"ref"`
	Decision string `json:"decision"`
}

// Crossing is one line of a change's record: what crossed, when, and why.
type Crossing struct {
	N      int    `json:"n"`
	At     string `json:"at"`
	Stage  string `json:"stage"`
	Object string `json:"object"`
	Note   string `json:"note,omitempty"`
}

// ProjectsParams asks for the projects the person works on, and for those
// in Also besides — a project a screen was opened on.
type ProjectsParams struct {
	Also []string `json:"also,omitempty"`
}

// ChangeDoc is a change as its folder holds it: the change described, every
// document of the path it has reached, in the data model, and what its work
// cost.
type ChangeDoc struct {
	Change        Change              `json:"change"`
	Document      string              `json:"document,omitempty"` // change.md
	Specification *meta.Specification `json:"specification,omitempty"`
	Plan          *meta.Plan          `json:"plan,omitempty"`
	Admission     *meta.Admission     `json:"admission,omitempty"`
	Execution     *meta.Execution     `json:"execution,omitempty"`
	Assurance     *meta.Assurance     `json:"assurance,omitempty"`
	Landing       *meta.Landing       `json:"landing,omitempty"`
	Record        []Crossing          `json:"record,omitempty"`
	Costs         []Cost              `json:"costs,omitempty"`
}

// Cost is one piece of model or tool work a change did, and what it spent.
type Cost struct {
	Area       int     `json:"area"`
	Unit       string  `json:"unit,omitempty"`
	What       string  `json:"what"`
	Actor      string  `json:"actor"`
	Model      string  `json:"model,omitempty"`
	Handed     int     `json:"handed,omitempty"`
	Input      int     `json:"input"`
	CacheRead  int     `json:"cache_read"`
	CacheWrite int     `json:"cache_write"`
	Output     int     `json:"output"`
	CostUSD    float64 `json:"cost_usd"`
	ElapsedMS  int64   `json:"elapsed_ms"`
}

// TraceParams names a candidate of a change, whose agent's steps are asked
// for.
type TraceParams struct {
	Dir       string `json:"dir"`
	Candidate string `json:"candidate"`
}

// ChatRef names a conversation: about a task, by the task's folder, or about
// a project, by the project's folder and no task.
type ChatRef struct {
	Project string `json:"project"`
	Dir     string `json:"dir,omitempty"`
}

// AskParams puts the person's words to the model, in a conversation.
type AskParams struct {
	ChatRef
	Text string `json:"text"`
}

// ChatMessage is one turn of a conversation.
type ChatMessage struct {
	At      time.Time `json:"at"`
	Role    string    `json:"role"` // person or model
	Text    string    `json:"text"`
	Model   string    `json:"model,omitempty"` // the model that answered
	CostUSD float64   `json:"cost_usd,omitempty"`
	Err     bool      `json:"err,omitempty"`
	// Sources are the pages of the web the answer cites.
	Sources []Source `json:"sources,omitempty"`
	// Ways are what the person can do now, offered with the turn: the
	// first the one the model would take.
	Ways []Way `json:"ways,omitempty"`
}

// Way is one way on offered to the person: what choosing it does, in
// their words, and the act it does to the task — resume, fix, respec,
// accept, refuse or close — with words where the act takes them, "" where
// the person is to say them; Cost, what taking it is likely to cost, ""
// where none was said.
type Way struct {
	Label string `json:"label"`
	Act   string `json:"act"`
	Words string `json:"words,omitempty"`
	Cost  string `json:"cost,omitempty"`
}

// Source is a page of the web an answer cites.
type Source struct {
	URL   string `json:"url"`
	Title string `json:"title,omitempty"`
}

// ChatState is a conversation as it stands: its turns, the answer being
// written, and what it spent.
type ChatState struct {
	ChatRef
	Messages []ChatMessage `json:"messages"`
	Partial  string        `json:"partial,omitempty"`
	Waiting  bool          `json:"waiting"`
	CostUSD  float64       `json:"cost_usd"`
}

// FileDiff is one file a unit's candidate changed: its path, the change as
// a unified diff against the estate as it stood before the change, and how
// many lines it added and removed. Unrecorded is a file of which the
// change kept no prior state and whose estate already holds the change
// landed: what it changed is not known, and is not guessed.
type FileDiff struct {
	Path       string `json:"path"`
	Unified    string `json:"unified"`
	Added      int    `json:"added"`
	Removed    int    `json:"removed"`
	New        bool   `json:"new,omitempty"`
	Unrecorded bool   `json:"unrecorded,omitempty"`
}

// FilesParams asks for a project's changes' files, unless they stand as
// they did when Known was answered.
type FilesParams struct {
	Project string `json:"project"`
	Known   string `json:"known,omitempty"`
}

// ProjectFiles is every file under a project's changes folder as it stands,
// and the changes a run carries now. Where they stand as Known said, it is
// Unchanged, and nothing else is told.
type ProjectFiles struct {
	Signature string      `json:"signature"`
	Unchanged bool        `json:"unchanged,omitempty"`
	Files     []FileStamp `json:"files,omitempty"`
	Running   []string    `json:"running,omitempty"` // the change folders carried now, where the service is
}

// FileStamp is a file under a project's changes folder — or, where Dir, a
// change's folder — its path under it, with forward slashes, its size and
// when it last changed: a change's folder changes when a document is added
// to it, and changes are shown newest first by it.
type FileStamp struct {
	Path     string    `json:"path"`
	Size     int64     `json:"size,omitempty"`
	Modified time.Time `json:"modified"`
	Dir      bool      `json:"dir,omitempty"`
}

// ReadParams asks for files under a project's changes folder, by their
// paths under it.
type ReadParams struct {
	Project string   `json:"project"`
	Paths   []string `json:"paths"`
}

// FileData is a file's content, by its path under the changes folder.
type FileData struct {
	Path string `json:"path"`
	Data []byte `json:"data"`
}

// AddParams is a project to carry runs on: a folder on the service's
// machine, or a repository's URL, cloned into the service's projects.
type AddParams struct {
	Path string `json:"path,omitempty"`
	URL  string `json:"url,omitempty"`
}

// Repository is a repository on GitHub the service's token reaches, which
// the service clones as a project when it is added by its URL.
type Repository struct {
	// Name is owner/name; URL where it is cloned from.
	Name        string `json:"name"`
	URL         string `json:"url"`
	Private     bool   `json:"private,omitempty"`
	Description string `json:"description,omitempty"`
	// Path is the folder it is cloned into; Added says it is among the
	// person's projects there already.
	Path  string `json:"path"`
	Added bool   `json:"added,omitempty"`
}

// EditParams is the change described, as its person wrote it.
type EditParams struct {
	Dir  string `json:"dir"`
	Text string `json:"text"`
}
