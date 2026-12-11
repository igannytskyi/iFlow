// Package tuning is every bound the work is held to that a person may
// change: how far an agent reads, how long it may go without progress, how
// much a conversation holds, how often a model is asked again. It is data,
// kept with the person's settings; a zero field is the default, so that a
// settings file holds only what the person changed, and a default that
// moves in a later build reaches everyone who did not.
package tuning

import (
	"fmt"
	"runtime"
	"sync"
	"time"

	"github.com/igannytskyi/iflow/config"
)

// Set is every bound, by who is held to it.
type Set struct {
	Agent   Agent   `json:"agent,omitzero"`
	Chat    Chat    `json:"chat,omitzero"`
	Flow    Flow    `json:"flow,omitzero"`
	Models  Models  `json:"models,omitzero"`
	Screen  Screen  `json:"screen,omitzero"`
	Service Service `json:"service,omitzero"`
}

// Filled is s with every zero field its default.
func (s Set) Filled() Set {
	return Set{Agent: s.Agent.Filled(), Chat: s.Chat.Filled(), Flow: s.Flow.Filled(), Models: s.Models.Filled(), Screen: s.Screen.Filled(), Service: s.Service.Filled()}
}

// Agent bounds an agent that carries a unit, or studies the code for a
// decision.
type Agent struct {
	// Attempts is how many one-shot answers a unit gets before its agent.
	Attempts int `json:"attempts,omitempty"`
	// MaxSteps bounds an agent's turns where no budget bounds its
	// spending: a model that costs nothing.
	MaxSteps int `json:"max_steps,omitempty"`
	// StallTime is how long an agent may work without changing a file;
	// it is told at half of it.
	StallTime Duration `json:"stall_time,omitzero"`
	// StallShare is how much of its budget an agent may spend without
	// changing a file; it is told at half of it.
	StallShare float64 `json:"stall_share,omitempty"`
	// IdleNudge and IdleStop are how many turns an unpaid agent may ask
	// again what it asked before it is told, and stopped; ReadNudge and
	// ReadStop, how many it may take without a change.
	IdleNudge int `json:"idle_nudge,omitempty"`
	IdleStop  int `json:"idle_stop,omitempty"`
	ReadNudge int `json:"read_nudge,omitempty"`
	ReadStop  int `json:"read_stop,omitempty"`
	// Repeats is how many times an agent may make the same call in a row,
	// or say it is done while its check fails, before it is stopped.
	Repeats int `json:"repeats,omitempty"`
	// TurnTokens bounds what one turn holds of the unit and the
	// conversation; past it the oldest tool answers are cut, all but the
	// KeepWhole latest messages.
	TurnTokens int `json:"turn_tokens,omitempty"`
	KeepWhole  int `json:"keep_whole,omitempty"`
	// YoursTokens bounds the files a unit changes, shown whole in every
	// turn; past it a file is shown by its outline.
	YoursTokens int `json:"yours_tokens,omitempty"`
	// StudySteps is how many tools a study calls at most when it is not
	// told; MendSteps, when it mends what it wrote before.
	StudySteps int `json:"study_steps,omitempty"`
	MendSteps  int `json:"mend_steps,omitempty"`
	// WholeLines is the longest file a read answers whole, and the most
	// lines one read answers; SearchLines, the most a search answers;
	// CheckLines, the longest output of a check kept whole.
	WholeLines  int `json:"whole_lines,omitempty"`
	SearchLines int `json:"search_lines,omitempty"`
	CheckLines  int `json:"check_lines,omitempty"`
	// HeadLines and TailLines are how much of the start and the end of an
	// output longer than CheckLines is kept; MarkedLines, how many of the
	// lines between that say what failed.
	HeadLines   int `json:"head_lines,omitempty"`
	TailLines   int `json:"tail_lines,omitempty"`
	MarkedLines int `json:"marked_lines,omitempty"`
	// FailedLines is how much of the end of a failing check an agent is
	// told when it is sent back; NudgeLines, when it is reminded of it
	// mid-work, or told its code does not build.
	FailedLines int `json:"failed_lines,omitempty"`
	NudgeLines  int `json:"nudge_lines,omitempty"`
	// RecentReads is how many steps back a read is still in the
	// conversation, so that reading it again is answered by pointing at it.
	RecentReads int `json:"recent_reads,omitempty"`
	// CheckTime bounds one run of a unit's check by a one-shot answer;
	// DiagnoseTime, how long a language server is waited for to start or
	// to say what is wrong with a file, before the build is asked instead.
	CheckTime    Duration `json:"check_time,omitzero"`
	DiagnoseTime Duration `json:"diagnose_time,omitzero"`
	// SuiteTime bounds one run of a check that is the estate's whole
	// suite, which takes minutes where a build or a few tests take seconds.
	SuiteTime Duration `json:"suite_time,omitzero"`
	// CallRunes and AnswerRunes bound a tool's call and its answer as the
	// trace keeps them; ReaderRunes, what a reader's answer may be.
	CallRunes   int `json:"call_runes,omitempty"`
	AnswerRunes int `json:"answer_runes,omitempty"`
	ReaderRunes int `json:"reader_runes,omitempty"`
}

// Filled is a with every zero field its default.
func (a Agent) Filled() Agent {
	d := Default().Agent
	return Agent{
		Attempts:     or(a.Attempts, d.Attempts),
		MaxSteps:     or(a.MaxSteps, d.MaxSteps),
		StallTime:    or(a.StallTime, d.StallTime),
		StallShare:   or(a.StallShare, d.StallShare),
		IdleNudge:    or(a.IdleNudge, d.IdleNudge),
		IdleStop:     or(a.IdleStop, d.IdleStop),
		ReadNudge:    or(a.ReadNudge, d.ReadNudge),
		ReadStop:     or(a.ReadStop, d.ReadStop),
		Repeats:      or(a.Repeats, d.Repeats),
		TurnTokens:   or(a.TurnTokens, d.TurnTokens),
		KeepWhole:    or(a.KeepWhole, d.KeepWhole),
		YoursTokens:  or(a.YoursTokens, d.YoursTokens),
		StudySteps:   or(a.StudySteps, d.StudySteps),
		MendSteps:    or(a.MendSteps, d.MendSteps),
		WholeLines:   or(a.WholeLines, d.WholeLines),
		SearchLines:  or(a.SearchLines, d.SearchLines),
		CheckLines:   or(a.CheckLines, d.CheckLines),
		HeadLines:    or(a.HeadLines, d.HeadLines),
		TailLines:    or(a.TailLines, d.TailLines),
		MarkedLines:  or(a.MarkedLines, d.MarkedLines),
		FailedLines:  or(a.FailedLines, d.FailedLines),
		NudgeLines:   or(a.NudgeLines, d.NudgeLines),
		RecentReads:  or(a.RecentReads, d.RecentReads),
		CheckTime:    or(a.CheckTime, d.CheckTime),
		DiagnoseTime: or(a.DiagnoseTime, d.DiagnoseTime),
		SuiteTime:    or(a.SuiteTime, d.SuiteTime),
		CallRunes:    or(a.CallRunes, d.CallRunes),
		AnswerRunes:  or(a.AnswerRunes, d.AnswerRunes),
		ReaderRunes:  or(a.ReaderRunes, d.ReaderRunes),
	}
}

// Chat bounds what a conversation with the person holds.
type Chat struct {
	// HistoryRunes is how much of the conversation so far is sent again;
	// LookRounds, how many tools it may call before it answers.
	HistoryRunes int `json:"history_runes,omitempty"`
	LookRounds   int `json:"look_rounds,omitempty"`
	// AboutTask and AboutProject bound what it is handed of a task, or of
	// the project, all its parts together; each part is bounded by its
	// own field below.
	AboutTask    int `json:"about_task,omitempty"`
	AboutProject int `json:"about_project,omitempty"`
	Spec         int `json:"spec_runes,omitempty"`
	Plan         int `json:"plan_runes,omitempty"`
	Unit         int `json:"unit_runes,omitempty"`
	Record       int `json:"record_runes,omitempty"`
	Trace        int `json:"trace_runes,omitempty"`
	TraceLines   int `json:"trace_lines,omitempty"`
	Document     int `json:"document_runes,omitempty"`
	Decisions    int `json:"decisions_runes,omitempty"`
	Tasks        int `json:"tasks_runes,omitempty"`
	// Made bounds what a stopped task's model is handed of what the
	// task made: its change, as a diff.
	Made int `json:"made_runes,omitempty"`
	// Explain bounds how long an explanation of a task is waited for.
	Explain Duration `json:"explain,omitzero"`
}

// Filled is c with every zero field its default.
func (c Chat) Filled() Chat {
	d := Default().Chat
	return Chat{
		HistoryRunes: or(c.HistoryRunes, d.HistoryRunes),
		LookRounds:   or(c.LookRounds, d.LookRounds),
		AboutTask:    or(c.AboutTask, d.AboutTask),
		AboutProject: or(c.AboutProject, d.AboutProject),
		Spec:         or(c.Spec, d.Spec),
		Plan:         or(c.Plan, d.Plan),
		Unit:         or(c.Unit, d.Unit),
		Record:       or(c.Record, d.Record),
		Trace:        or(c.Trace, d.Trace),
		TraceLines:   or(c.TraceLines, d.TraceLines),
		Document:     or(c.Document, d.Document),
		Decisions:    or(c.Decisions, d.Decisions),
		Tasks:        or(c.Tasks, d.Tasks),
		Made:         or(c.Made, d.Made),
		Explain:      or(c.Explain, d.Explain),
	}
}

// Flow bounds a change carried through the areas.
type Flow struct {
	// BudgetUSD is what one change may spend, all its models together,
	// and ReviewRounds how often a specification and a plan are reviewed,
	// where the person's settings name neither.
	BudgetUSD    float64 `json:"budget_usd,omitempty"`
	ReviewRounds int     `json:"review_rounds,omitempty"`
	// PackTokens bounds what one agent is handed, and so how large a unit
	// the planner may make.
	PackTokens int `json:"pack_tokens,omitempty"`
	// PersonRounds is how many times a person may send a specification
	// back; Refusals, how many times a change the person did not affirm is
	// carried again.
	PersonRounds int `json:"person_rounds,omitempty"`
	Refusals     int `json:"refusals,omitempty"`
	// StudyShare is how much of a change's budget one decision may spend
	// studying the code.
	StudyShare float64 `json:"study_share,omitempty"`
	// StopLooked is how often a run looks whether a person asked it to
	// stop from another screen.
	StopLooked Duration `json:"stop_looked,omitzero"`
	// AheadLooked is how often a change waiting for one ahead of it —
	// admitted first, carried now, with files they share — looks whether
	// that one has landed or stopped.
	AheadLooked Duration `json:"ahead_looked,omitzero"`
	// OneLines is the most lines the files a change may touch hold, all
	// together, for one agent to carry it whole; a larger change is
	// divided by the planner.
	OneLines int `json:"one_lines,omitempty"`
	// ProbeTime bounds one probe of a tool the estate's commands call,
	// before a run.
	ProbeTime Duration `json:"probe_time,omitzero"`
}

// Filled is f with every zero field its default.
func (f Flow) Filled() Flow {
	d := Default().Flow
	return Flow{
		BudgetUSD:    or(f.BudgetUSD, d.BudgetUSD),
		ReviewRounds: or(f.ReviewRounds, d.ReviewRounds),
		PackTokens:   or(f.PackTokens, d.PackTokens),
		PersonRounds: or(f.PersonRounds, d.PersonRounds),
		Refusals:     or(f.Refusals, d.Refusals),
		StudyShare:   or(f.StudyShare, d.StudyShare),
		StopLooked:   or(f.StopLooked, d.StopLooked),
		AheadLooked:  or(f.AheadLooked, d.AheadLooked),
		OneLines:     or(f.OneLines, d.OneLines),
		ProbeTime:    or(f.ProbeTime, d.ProbeTime),
	}
}

// Models bounds how a model is asked.
type Models struct {
	// Retries is how often a request that failed for a reason that passes
	// is sent again; Backoff, the longest wait between two.
	Retries int      `json:"retries,omitempty"`
	Backoff Duration `json:"backoff,omitzero"`
	// BackoffFirst is the first wait, doubled on each attempt after it,
	// where the server does not say how long.
	BackoffFirst Duration `json:"backoff_first,omitzero"`
	// Timeout bounds one request; MaxTokens, what one answer says, where
	// the role does not say; ThinkTokens, what a reasoning model may think
	// before it, apart, so that a model that thinks long does not think
	// away the room its answer needs.
	Timeout     Duration `json:"timeout,omitzero"`
	MaxTokens   int      `json:"max_tokens,omitempty"`
	ThinkTokens int      `json:"think_tokens,omitempty"`
	// PricesFresh is how long the prices read from OpenRouter are trusted;
	// PricesTime, how long they are waited for.
	PricesFresh Duration `json:"prices_fresh,omitzero"`
	PricesTime  Duration `json:"prices_time,omitzero"`
	// KeyHeld is how long a key read from the keychain is held before it
	// is read again.
	KeyHeld Duration `json:"key_held,omitzero"`
	// ReadyTime bounds the question of whether a server can be paid,
	// asked before a run.
	ReadyTime Duration `json:"ready_time,omitzero"`
}

// Filled is m with every zero field its default.
func (m Models) Filled() Models {
	d := Default().Models
	return Models{
		Retries:      or(m.Retries, d.Retries),
		Backoff:      or(m.Backoff, d.Backoff),
		BackoffFirst: or(m.BackoffFirst, d.BackoffFirst),
		Timeout:      or(m.Timeout, d.Timeout),
		MaxTokens:    or(m.MaxTokens, d.MaxTokens),
		ThinkTokens:  or(m.ThinkTokens, d.ThinkTokens),
		PricesFresh:  or(m.PricesFresh, d.PricesFresh),
		PricesTime:   or(m.PricesTime, d.PricesTime),
		KeyHeld:      or(m.KeyHeld, d.KeyHeld),
		ReadyTime:    or(m.ReadyTime, d.ReadyTime),
	}
}

// Screen bounds what the window and the terminal wait for.
type Screen struct {
	// Notice bounds how long a notice to the system is waited for.
	Notice Duration `json:"notice,omitzero"`
	// Looked is how often the window looks at a project whose runs it
	// was not told about; Relist, how often it asks the service for the
	// runs; Redial, how long it waits before connecting again to a service
	// that ended; Refresh, how often the terminal asks for the projects.
	Looked  Duration `json:"looked,omitzero"`
	Relist  Duration `json:"relist,omitzero"`
	Redial  Duration `json:"redial,omitzero"`
	Refresh Duration `json:"refresh,omitzero"`
	// Rex is what a task's panes in Rex wait for.
	Rex Rex `json:"rex,omitzero"`
}

// Rex bounds what a task's panes in Rex wait for: Look, how often a pane
// looks again at what it is not told; Read, how often a who's console is
// read for what it said; Renew, how often a pane looks
// whether a later build of iflow is in its place; Begins, how long a task
// started from Rex is waited on to have its folder.
type Rex struct {
	Look   Duration `json:"look,omitzero"`
	Read   Duration `json:"read,omitzero"`
	Renew  Duration `json:"renew,omitzero"`
	Begins Duration `json:"begins,omitzero"`
	// Changes is how often the changes pane's git looks at the intent's
	// worktree again: how soon what an agent writes is seen.
	Changes Duration `json:"changes,omitzero"`
}

// Filled is r with every zero field its default.
func (r Rex) Filled() Rex {
	d := Default().Screen.Rex
	return Rex{Look: or(r.Look, d.Look), Read: or(r.Read, d.Read), Renew: or(r.Renew, d.Renew), Begins: or(r.Begins, d.Begins), Changes: or(r.Changes, d.Changes)}
}

// Filled is s with every zero field its default.
func (s Screen) Filled() Screen {
	d := Default().Screen
	return Screen{Notice: or(s.Notice, d.Notice), Looked: or(s.Looked, d.Looked), Relist: or(s.Relist, d.Relist),
		Redial: or(s.Redial, d.Redial), Refresh: or(s.Refresh, d.Refresh), Rex: s.Rex.Filled()}
}

// Service bounds how long a screen waits on the service's life.
type Service struct {
	// Start is how long a service just started is waited for to listen;
	// End, how long one asked to end is waited for to keep its runs and
	// go; Kept, how long one another keeps (systemd) is waited for to
	// listen again, as across a deploy.
	Start Duration `json:"start,omitzero"`
	// Clone is how long, beyond Start, a project the service is asked to
	// add is waited for: a repository it clones takes its time.
	Clone Duration `json:"clone,omitzero"`
	End   Duration `json:"end,omitzero"`
	Kept  Duration `json:"kept,omitzero"`
	// Heavy is how many heavy commands — an estate's suite, a unit's
	// check — the service runs at once, its runs together.
	Heavy int `json:"heavy,omitempty"`
}

// Filled is s with every zero field its default.
func (s Service) Filled() Service {
	d := Default().Service
	return Service{Start: or(s.Start, d.Start), Clone: or(s.Clone, d.Clone), End: or(s.End, d.End), Kept: or(s.Kept, d.Kept), Heavy: or(s.Heavy, d.Heavy)}
}

// Default is every bound as it is where the person set none: the values
// of config/tuning.json, which says why each is what it is, and the one a
// file cannot know — how many heavy commands run at once, half the cores
// of the machine the program runs on.
func Default() Set { return defaults() }

var defaults = sync.OnceValue(func() Set {
	var d Set
	if _, err := config.Read("tuning.json", &d); err != nil {
		// The file is built into the program; one that does not read is a
		// defect of the build, which its tests fail on, never of a run.
		panic("config/tuning.json: " + err.Error())
	}
	d.Service.Heavy = max(1, runtime.NumCPU()/2)
	return d
})

// Duration is a time.Duration written as people write one: "15m", "2s".
type Duration time.Duration

// D is d as a time.Duration.
func (d Duration) D() time.Duration { return time.Duration(d) }

// MarshalText implements encoding.TextMarshaler.
func (d Duration) MarshalText() ([]byte, error) { return []byte(time.Duration(d).String()), nil }

// UnmarshalText implements encoding.TextUnmarshaler.
func (d *Duration) UnmarshalText(b []byte) error {
	v, err := time.ParseDuration(string(b))
	if err != nil {
		return fmt.Errorf("a duration, as 15m or 2s: %w", err)
	}
	*d = Duration(v)
	return nil
}

func or[T comparable](v, otherwise T) T {
	var zero T
	if v == zero {
		return otherwise
	}
	return v
}
