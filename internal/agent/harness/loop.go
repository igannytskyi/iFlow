package harness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/igannytskyi/iflow/internal/agent/llm"
	"github.com/igannytskyi/iflow/internal/tuning"
)

// Chatter is a model that holds a conversation and calls tools: what an
// agent in a loop is made of.
type Chatter interface {
	Name() string
	Chat(ctx context.Context, msgs []llm.Message, tools []llm.Tool) (llm.Message, llm.Usage, error)
}

// Loop is this method's own agent: a model that calls tools, in a loop the
// harness owns. It runs on any model served over the chat-completions
// protocol. What it borrows from the agents that work — Claude Code, Aider,
// SWE-agent — is that the agent reads before it writes, edits rather than
// rewrites, runs the check itself and goes on until it passes; and that the
// harness, not the agent, decides when it is done: an agent that says it is
// done while the check fails is told so and goes on.
type Loop struct {
	Model Chatter
	// Bounds are what the agent is held to; their defaults where zero.
	Bounds tuning.Agent
}

// Name implements Executor.
func (l Loop) Name() string { return "agent " + l.Model.Name() }

// Version implements Executor.
func (l Loop) Version() string { return "loop/2" }

const loopSystem = `You carry out one unit of work in a repository, with tools, until it is done.

How to work:
- Read before you change anything: read_file the files you will change and the ones they use. To find where a name is defined or who uses it, ask find_definition or find_callers — the estate's model of its code — before searching its text; never guess where it is.
- Change the least that reaches the goal. Prefer edit_file, with old text copied exactly from read_file's output (without the line numbers) and enough of it to occur once. Write a whole file only when it is new or short.
- Change only files in the unit's scope; the harness refuses anything else. If the goal cannot be reached without changing a file outside the scope, say so and stop.
- Each write and edit answers whether the code still builds: mend what it names before anything else.
- After changing files, call run_check. Read what fails, fix it, and run it again. To see which test fails and why — a panic names no test — run_tests runs the tests matching a name under a folder, each with its output. Do not stop while it fails because of your files.
- Do not change tests to make them pass unless the unit is the one that writes them.
- Tests written for this change before you are not yours to change, and may be wrong. If the check fails in them — a test's own setup or fakes (a config missing what the code needs, a fake that does not do what it stands for), a panic whose cause is what a test handed in — and no change to your files can pass them, call cannot at once, naming the test file and the line and what is wrong there; that file is written again, and you are carried again after it.
- If the unit cannot be done as it is asked — what it relies on does not exist, what it must change is outside its scope — call cannot with why, at once; do not search on for what is not there.
- When the check passes, answer without calling a tool, in two sentences: what you changed and why. The harness runs the check once more; if it fails, you are told and go on.`

// An agent is held to its progress, not to a count of its steps. Progress
// is a change to its files; an agent that has spent StallShare of its
// budget since it last changed anything is stopped, told first at half of
// that. Steps say nothing of either: on 11-23 an agent stopped at twelve was
// reading what it needed, and one let read on read 155 times and wrote
// nothing. Where there is no budget — a model that costs nothing — steps
// are all there is to count: IdleStop of them asking again what was asked,
// ReadStop of them without a change. And whatever it pays, an agent is held
// to time without progress: StallTime with no change stops it, told first
// at half of that. The bounds are tuning.Agent's.

// waits are the tools that run the estate's own commands: the time they
// take is the estate's, not the agent's going round.
var waits = map[string]bool{"run_check": true, "run_tests": true}

// clock is the time now: the loop's, which a test may move.
var clock = time.Now

// maxRead is the most a unit's agent may read, all its turns together;
// none unless the task says: the turns together re-send the same context,
// so their sum measures spending, which BudgetUSD bounds.
func maxRead(t Task) int {
	return t.MaxRead
}

// Run implements Executor.
func (l Loop) Run(ctx context.Context, t Task, emit func(Event)) (Result, error) {
	if l.Model == nil {
		return Result{Terminal: FailedSubstrate}, errNoModel
	}
	b := l.Bounds.Filled()
	if t.CheckTime > 0 {
		b.CheckTime = tuning.Duration(t.CheckTime)
	}
	ws := &workspace{bounds: b, dir: t.Workspace, tests: t.Tests, widen: t.Widen, faults: t.Faults, libraries: t.Libraries, scope: slices.Clone(t.Scope), check: t.Check, first: t.First, graph: t.Graph, judge: t.Judge, quick: t.Quick, diagnose: t.Diagnose, focus: t.Focus, keep: t.Keep, ctx: ctx}
	msgs := []llm.Message{{Role: "system", Content: loopSystem}, {Role: "user", Content: prompt(t) + libraryNote(t.Libraries)}}
	// What the agent was handed stays in every turn, whole: the tests it
	// must pass, what it reads, the declarations around them — handed once
	// and cut later, it was read again by tools, turn after turn. Only the
	// files it changes are sent as they stand now, not as they were.
	held := msgs[1]
	if t.Held != "" {
		held.Content = prompt(Task{Goal: t.Goal, Scope: t.Scope, Check: t.Check, Context: t.Held}) + libraryNote(t.Libraries)
	}
	// Steps bound a run only where no budget does.
	maxSteps := t.MaxSteps
	if maxSteps <= 0 {
		maxSteps = b.MaxSteps
		if t.BudgetUSD > 0 {
			maxSteps = math.MaxInt
		}
	}
	paid := t.BudgetUSD > 0
	progressAt := 0.0       // what had been spent when the agent last changed a file
	progressWhen := clock() // and when
	var res Result
	started := time.Now()
	end := func(terminal, summary string) (Result, error) {
		res.Terminal, res.Summary, res.Elapsed, res.Widened = terminal, summary, time.Since(started), ws.widened
		emit(Event{At: time.Now(), Kind: Ended, Detail: terminal + ": " + summary, Usage: res.Usage})
		return res, nil
	}
	// A loop is the same call made again and again with nothing between:
	// reading a file again later — after other reading, or after its old
	// answer was cut from the conversation — is work, not a loop.
	last, again := "", 0
	// Reading is how an agent starts; reading on and on without changing
	// anything, while the check fails, is how a weak model goes round. It is
	// told so once, and stopped if it goes on.
	idle, nudged, renudged := 0, false, false
	asked := map[string]bool{}
	unchanged := 0
	refusedDone := 0
	for res.Steps < maxSteps {
		if ctx.Err() != nil {
			return end(Cancelled, "stopped")
		}
		if t.BudgetUSD > 0 && res.Usage.CostUSD >= t.BudgetUSD {
			return end(Exhausted, fmt.Sprintf("the budget of $%.2f was spent", t.BudgetUSD))
		}
		if read := res.Usage.In(); maxRead(t) > 0 && read >= maxRead(t) {
			return end(Exhausted, fmt.Sprintf("read %d tokens, the most one unit may; a unit that needs more is too large or cannot be done as it is asked", read))
		}
		sent := compact(msgs, b.TurnTokens, b.KeepWhole)
		if res.Turns >= 2 {
			// What the estate says is an index by now; what the unit is
			// writing is never cut — the files it may change, as they stand,
			// so that it does not read its own work again and again.
			sent[1] = held
			if mine := yours(ws.dir, ws.scope, b.YoursTokens); mine != "" {
				sent[1].Content += mine
			}
		}
		msg, u, err := l.Model.Chat(ctx, sent, specs(b))
		res.Usage = res.Usage.Add(u)
		res.Turns++
		emit(Event{At: time.Now(), Kind: Spent, Usage: u})
		if err != nil {
			if ctx.Err() != nil {
				return end(Cancelled, "stopped")
			}
			res.Elapsed = time.Since(started)
			res.Terminal, res.Summary = FailedSubstrate, err.Error()
			emit(Event{At: time.Now(), Kind: Ended, Detail: err.Error(), Usage: res.Usage})
			return res, err
		}
		msg.Role = "assistant"
		msgs = append(msgs, msg)
		if s := strings.TrimSpace(msg.Content); s != "" {
			emit(Event{At: time.Now(), Kind: Said, Detail: s})
		}
		if len(msg.ToolCalls) == 0 {
			// The agent says it is done; the harness sees for itself.
			if len(t.Check) == 0 {
				return end(Candidate, strings.TrimSpace(msg.Content))
			}
			began := clock()
			ok, out, judged := ws.run()
			progressWhen = progressWhen.Add(clock().Sub(began))
			res.Steps++
			emit(Event{At: time.Now(), Kind: Called, Tool: "Check", Detail: strings.Join(t.Check, " ")})
			emit(Event{At: time.Now(), Kind: Got, Detail: tail(out, 6)})
			if missing := unprovided(t); ok && len(missing) > 0 {
				if refusedDone++; refusedDone >= 3 {
					return end(Exhausted, "said it was done three times without what it was to provide: "+strings.Join(missing, ", "))
				}
				msgs = append(msgs, llm.Message{Role: "user", Content: unprovidedSaid(missing)})
				continue
			}
			if ok {
				return end(Candidate, strings.TrimSpace(msg.Content))
			}
			if judged == "" {
				if outside := faultsOutside(faults(t, out), ws.scope); len(outside) > 0 {
					res.Blames = outside
					return end(FailedTask, "the check fails in "+strings.Join(outside, ", ")+", which this unit may not change: "+faultsIn(out, outside))
				}
			}
			if refusedDone++; refusedDone >= b.Repeats {
				return end(Exhausted, fmt.Sprintf("said it was done %d times while the check failed: %s", refusedDone, tail(out, 8)))
			}
			why := judged
			if why == "" {
				why = tail(out, 60)
			}
			msgs = append(msgs, llm.Message{Role: "user", Content: "You are not done: the check `" + strings.Join(t.Check, " ") + "` fails.\n\n" + why + "\n\nFix it and run the check again."})
			continue
		}
		for _, call := range msg.ToolCalls {
			res.Steps++
			emit(Event{At: time.Now(), Kind: Called, Tool: call.Function.Name, Detail: clip(call.Function.Arguments, b.CallRunes)})
			key := call.Function.Name + call.Function.Arguments
			if key == last {
				again++
			} else {
				last, again = key, 1
			}
			if again >= b.Repeats {
				return end(Terminated, fmt.Sprintf("the same call was made %d times in a row — %s", again, call.Function.Name))
			}
			ws.last.ran = false
			ws.calls++
			began := clock()
			answer, kind, changed, blocked := l.call(ws, call)
			if waits[call.Function.Name] {
				// Waiting on the estate's own commands is not going round:
				// a suite of minutes, run twice, would otherwise stop an
				// agent that has done nothing wrong.
				progressWhen = progressWhen.Add(clock().Sub(began))
			}
			if blocked != nil {
				emit(Event{At: time.Now(), Kind: Said, Detail: blocked.Error()})
				res.Cannot, res.Blames, res.BlamedTests = blocked.Why, blocked.Files, blocked.Tests
				return end(FailedTask, blocked.Why) // the agent says it cannot be done as asked
			}
			switch {
			case changed:
				last = "" // the workspace changed: the same call now asks something new
				idle, nudged, renudged, unchanged = 0, false, false, 0
				progressAt, progressWhen = res.Usage.CostUSD, clock()
				asked = map[string]bool{}
			case kind == Got && !asked[key]:
				// Something not asked before since the last change — a file
				// not read, a test not run — is finding out, not going round.
				asked[key] = true
			default:
				idle++
			}
			emit(Event{At: time.Now(), Kind: kind, Tool: call.Function.Name, Detail: clip(answer, b.AnswerRunes)})
			msgs = append(msgs, llm.Message{Role: "tool", ToolCallID: call.ID, Name: call.Function.Name, Content: answer})
			if !changed {
				unchanged++
			}
			if idleFor := clock().Sub(progressWhen); idleFor >= b.StallTime.D() {
				return end(Exhausted, fmt.Sprintf("worked %s since it last changed anything — no progress for %s", idleFor.Round(time.Minute), b.StallTime.D()))
			}
			if stalled := res.Usage.CostUSD - progressAt; paid && stalled >= b.StallShare*t.BudgetUSD {
				return end(Exhausted, fmt.Sprintf("spent $%.2f since it last changed anything — %.0f%% of its budget with no progress", stalled, 100*b.StallShare))
			}
			if !paid && (idle >= b.IdleStop || unchanged >= b.ReadStop) {
				return end(Exhausted, fmt.Sprintf("read for %d steps without changing anything", max(idle, unchanged)))
			}
			// What fails only in files this unit may not change, no agent of
			// this unit can mend: the run says so now, so that what wrote
			// them is carried again, rather than spend its steps.
			if ws.last.ran && !ws.last.ok && ws.last.why == "" {
				if outside := faultsOutside(faults(t, ws.last.out), ws.scope); len(outside) > 0 {
					res.Blames = outside
					return end(FailedTask, "the check fails in "+strings.Join(outside, ", ")+", which this unit may not change: "+faultsIn(ws.last.out, outside))
				}
			}
		}
		// After the turn's answers, never between them: the protocol wants
		// each call answered before anything else is said.
		// Reads count whatever the agent pays: on 12-06–12-08 paid agents
		// read 50–116 times without a change and were stopped at the stall
		// bound, told once. A paid one is told when it reads ReadNudge times
		// with no change, and again at ReadStop, before its time runs out.
		stalling := paid && res.Usage.CostUSD-progressAt >= b.StallShare*t.BudgetUSD/2 || clock().Sub(progressWhen) >= b.StallTime.D()/2
		again := paid && nudged && !renudged && unchanged >= b.ReadStop
		if again || !nudged && (stalling || unchanged >= b.ReadNudge || (!paid && idle >= b.IdleNudge)) {
			if nudged {
				renudged = true
			}
			nudged = true
			nudge := "You have read a good while without changing anything. You have read enough: change the file that makes the check pass now, or say in one sentence why no change in your scope can."
			if f := firstFaults(faults(t, ws.last.out), 3); !ws.last.ok && f != "" { // the check as it last ran
				nudge += "\n\nThe check fails here — change these lines first:\n" + f
			}
			msgs = append(msgs, llm.Message{Role: "user", Content: nudge})
		}
	}
	return end(Exhausted, fmt.Sprintf("stopped after %d steps without finishing", res.Steps))
}

// libraryNote says where the source of the libraries the estate uses can
// be read.
func libraryNote(dirs []string) string {
	if len(dirs) == 0 {
		return ""
	}
	return "\n# Libraries\n\nThe source of the libraries this estate uses can be read under " + strings.Join(dirs, " and ") + ". Read a library's source before you use a name of it you are not sure of.\n"
}

// compact is the conversation as sent: the system, the unit and the
// latest turns whole, and the older tool answers whole too while the turn
// fits within turnTokens — cut to their first lines, oldest first, only as
// far as it does not. The keepWhole latest messages keep their answers
// whole, whatever the bound: what the agent just asked for, it is shown.
func compact(msgs []llm.Message, turnTokens, keepWhole int) []llm.Message {
	out := make([]llm.Message, len(msgs))
	copy(out, msgs)
	size := 0
	for _, m := range out {
		size += tokens(m.Content)
	}
	for i := 2; i < len(out)-keepWhole && size > turnTokens; i++ {
		if out[i].Role == "tool" && len(out[i].Content) > 240 {
			was := tokens(out[i].Content)
			out[i].Content = clip(out[i].Content, 160) + "\n[cut: this answer is old; call the tool again if you need it]"
			size -= was - tokens(out[i].Content)
		}
	}
	return out
}

// tokens is about how many tokens s is, as the estate counts them.
func tokens(s string) int { return (len(s) + 3) / 4 }

// call carries out one tool call, and says what it answered, what kind of
// step that was, and whether the agent said its unit cannot be done.
func (l Loop) call(ws *workspace, call llm.ToolCall) (answer string, kind Kind, changed bool, blocked *Blocked) {
	t, ok := lookup(call.Function.Name)
	if !ok {
		return "there is no tool called " + call.Function.Name, Refused, false, nil
	}
	args := map[string]string{}
	var raw map[string]any
	if call.Function.Arguments != "" && json.Unmarshal([]byte(repairArgs(call.Function.Arguments)), &raw) != nil {
		return "the arguments are not JSON", Refused, false, nil
	}
	for k, v := range raw {
		args[k] = argument(v)
	}
	out, err := t.run(ws, args)
	var b Blocked
	switch {
	case errors.As(err, &b):
		return "", Got, false, &b
	case err == nil:
		return out, Got, t.writes, nil
	case errors.As(err, new(errRefused)):
		return "refused: " + err.Error(), Refused, false, nil
	default:
		return "error: " + err.Error(), Got, false, nil
	}
}

// argument is a tool argument as a tool reads it: a list one item a line,
// anything else as it prints.
func argument(v any) string {
	if list, ok := v.([]any); ok {
		items := make([]string, len(list))
		for i, item := range list {
			items[i] = fmt.Sprint(item)
		}
		return strings.Join(items, "\n")
	}
	return fmt.Sprint(v)
}

// index is what the estate said, with each long section cut to its heading:
// firstFaults is what the first n faults said.
func firstFaults(fs []Fault, n int) string {
	var got []string
	for _, f := range fs[:min(n, len(fs))] {
		got = append(got, f.Text)
	}
	return strings.Join(got, "\n")
}

// yours is the files of scope as they stand in the workspace at dir, whole
// while they fit within budget tokens, by their first lines past it; ""
// while none is written.
func yours(dir string, scope []string, budget int) string {
	var b strings.Builder
	for _, rel := range scope {
		src, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil {
			continue
		}
		text := string(src)
		if (len(text)+3)/4 > budget {
			var heads []string
			for i, line := range strings.Split(text, "\n") {
				if t := strings.TrimSpace(line); line != "" && line[0] != ' ' && line[0] != '\t' && t != "}" && t != ")" {
					heads = append(heads, fmt.Sprintf("%d: %s", i+1, line))
				}
			}
			text = strings.Join(heads, "\n") + "\n(too long to show whole in every turn: its top-level lines, each with its number — read it by parts)"
		}
		budget -= (len(text) + 3) / 4
		fmt.Fprintf(&b, "\n## %s, as it stands now\n\n```\n%s\n```\n", rel, strings.TrimRight(text, "\n"))
	}
	if b.Len() == 0 {
		return ""
	}
	return "\n# The files you may change, as they stand now — never cut; do not read them again\n" + b.String()
}
