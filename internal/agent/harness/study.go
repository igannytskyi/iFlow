package harness

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/igannytskyi/iflow/internal/agent/llm"
	"github.com/igannytskyi/iflow/internal/tuning"
)

// A study is an agent that decides, not one that changes: the author of a
// specification, the planner. It is handed what the framework knows — the
// estate's graph and map — and reads on with the tools that only read, as
// far as its decision needs, before it answers. What it decides is decided
// on the code, not on a guess at it.

// Study is one decision taken with the estate at hand.
type Study struct {
	Dir    string // the estate, read and never written
	Graph  Graph  // its model of its code
	System string // what the decision is and how it is answered
	Prompt string // what the framework hands it
	// MaxSteps bounds the reading by the tools called — the bounds'
	// StudySteps when zero — and BudgetUSD by what it spent, where given: whichever comes
	// first, the agent is asked to answer with what it has. A cheap model
	// reaches no budget, so the steps always bound it.
	MaxSteps  int
	BudgetUSD float64
	// Bounds are what its reading is held to; their defaults where zero.
	Bounds tuning.Agent
}

// Study has m read what it needs and answer: the answer, what it cost, and
// how many tools it called.
func (s Study) Run(ctx context.Context, m Chatter, emit func(Event)) (string, llm.Usage, int, error) {
	b := s.Bounds.Filled()
	reader := NewReader(ctx, b, s.Dir).WithGraph(s.Graph)
	system := s.System + "\n\nBefore you answer, study the code your decision is about: ask find_definition and find_callers — the estate's graph — where things are and what calls what, then read_file what you must see whole. Read what the decision needs and no more; when you know, answer without calling a tool, in the form asked, and nothing else."
	msgs := []llm.Message{{Role: "system", Content: system}, {Role: "user", Content: s.Prompt}}
	tools := reader.Tools()
	steps := s.MaxSteps
	if steps <= 0 {
		steps = b.StudySteps
	}
	var used llm.Usage
	calls := 0
	nudged, overrun, told := false, false, false
	for turn := 0; ; turn++ {
		offered := tools
		if (s.BudgetUSD > 0 && used.CostUSD >= s.BudgetUSD) || calls >= steps {
			// Enough has been read: the answer is asked for, with no tool.
			offered = nil
			if !told {
				told = true
				msgs = append(msgs, llm.Message{Role: "user", Content: "You have read enough. Answer now, in the form asked, with what you know."})
			}
		}
		msg, u, err := m.Chat(ctx, compact(msgs, b.TurnTokens, b.KeepWhole), offered)
		used = used.Add(u)
		emit(Event{At: time.Now(), Kind: Spent, Usage: u})
		if err != nil {
			return "", used, calls, err
		}
		msg.Role = "assistant"
		msgs = append(msgs, msg)
		if len(msg.ToolCalls) == 0 {
			answer := strings.TrimSpace(msg.Content)
			if answer == "" && !nudged {
				// An empty turn — the thinking took the whole answer — is
				// asked once more, with everything read kept, rather than
				// the study thrown away and begun again.
				nudged = true
				msgs = append(msgs, llm.Message{Role: "user", Content: "Your answer was empty. Answer now, in the form asked, with what you know."})
				continue
			}
			return answer, used, calls, nil
		}
		if offered == nil {
			// Asked to answer, it reached for a tool again: each call is
			// answered that reading is over, and it is asked once more —
			// a second time it is refused.
			if overrun {
				return "", used, calls, fmt.Errorf("it called tools after it was asked to answer, twice")
			}
			overrun = true
			for _, call := range msg.ToolCalls {
				msgs = append(msgs, llm.Message{Role: "tool", ToolCallID: call.ID, Name: call.Function.Name, Content: "Reading is over: no tool can be called now. Answer with what you know."})
			}
			continue
		}
		for _, call := range msg.ToolCalls {
			calls++
			emit(Event{At: time.Now(), Kind: Called, Tool: call.Function.Name, Detail: clip(call.Function.Arguments, b.CallRunes)})
			answer := reader.Call(call)
			emit(Event{At: time.Now(), Kind: Got, Tool: call.Function.Name, Detail: clip(answer, b.AnswerRunes)})
			msgs = append(msgs, llm.Message{Role: "tool", ToolCallID: call.ID, Name: call.Function.Name, Content: answer})
		}
	}
}
