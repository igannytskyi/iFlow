package harness

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/igannytskyi/iflow/internal/agent/llm"
)

// Time the estate's own suite takes is not the agent's going round: an
// agent that runs a check of minutes again and again is not stopped for
// working without progress while it waits on it.
func TestWaitingOnTheCheckIsNoStall(t *testing.T) {
	ws := t.TempDir()
	ticks := filepath.Join(ws, ".ticks")
	if err := os.Mkdir(ticks, 0o755); err != nil {
		t.Fatal(err)
	}
	// Time moves only while the check runs: ten minutes a run, each run
	// leaving a mark the clock counts.
	base, was := time.Now(), clock
	clock = func() time.Time {
		marks, _ := os.ReadDir(ticks)
		return base.Add(time.Duration(len(marks)) * 10 * time.Minute)
	}
	t.Cleanup(func() { clock = was })
	turns := []llm.Message{
		calling("run_check", nil),
		calling("list_dir", map[string]string{"path": "."}),
		calling("run_check", nil),
		{Content: "done"},
	}
	var sent [][]llm.Message
	res, _ := Loop{Model: chatting{sent: &sent, turns: turns}}.Run(context.Background(),
		Task{Workspace: ws, Goal: "g", Scope: []string{"out.txt"}, BudgetUSD: 1000, Check: []string{"sh", "-c", "mktemp .ticks/t.XXXXXX >/dev/null"}},
		func(Event) {})
	if res.Terminal != Candidate {
		t.Errorf("an agent waiting on its check ended %s: %s", res.Terminal, res.Summary)
	}
}

// streamRun carries a run over a stream a fake program prints, giving back
// what the run made of it: the same way the Claude Code program's stream
// reaches the harness, without the program.
func streamRun(t *testing.T, lines ...string) (Result, []Event) {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "claude")
	body := "#!/bin/sh\ncat <<'STREAM'\n" + strings.Join(lines, "\n") + "\nSTREAM\n"
	if err := os.WriteFile(bin, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	var events []Event
	res, err := ClaudeCode{Binary: bin}.Run(context.Background(),
		Task{Workspace: dir, Goal: "one unit", Scope: []string{"out.txt"}},
		func(e Event) { events = append(events, e) })
	if err != nil {
		t.Fatalf("the run ended: %v", err)
	}
	return res, events
}

// plainUsage is one message's whole usage, as its events carry it.
const plainUsage = `{"input_tokens":10,"cache_read_input_tokens":100,"cache_creation_input_tokens":5,"output_tokens":50}`

// callOf is a tool call of id running command.
func callOf(id, command string) string {
	return `{"type":"tool_use","id":"` + id + `","name":"Bash","input":{"command":"` + command + `"}}`
}

// assistant is one assistant event carrying a message by its id and its
// blocks, each with that message's whole usage.
func assistant(id string, blocks ...string) string {
	return `{"type":"assistant","message":{"id":"` + id + `","model":"m","usage":` + plainUsage + `,"content":[` + strings.Join(blocks, ",") + `]}}`
}

const thinking = `{"type":"thinking","thinking":"let me see"}`
const bashCall = `{"type":"tool_use","name":"Bash","input":{"command":"ls"}}`

// CR-023-01: one assistant message is counted once by its id, whatever
// events carry it.
func TestOneAssistantMessageCountsOnceByItsID(t *testing.T) {
	res, _ := streamRun(t,
		assistant("msg_1", thinking),
		assistant("msg_1", bashCall),
	)
	if res.Turns != 1 {
		t.Errorf("one assistant message, sent by two events, counted %d turns", res.Turns)
	}
	if res.Usage.Input != 10 || res.Usage.CacheRead != 100 || res.Usage.CacheWrite != 5 || res.Usage.Output != 50 {
		t.Errorf("the run's tokens are %+v, not that usage once", res.Usage)
	}
}

// CR-023-02: each tool call of a message is one step, however many events
// carry the message, and every tool call of the message adds its own step.
func TestEachToolCallOfAMessageIsOneStep(t *testing.T) {
	res, _ := streamRun(t,
		assistant("msg_1", bashCall),
		assistant("msg_1", bashCall),
		assistant("msg_1", `{"type":"tool_use","name":"Read","input":{"file_path":"/x"}}`),
	)
	if res.Steps != 2 {
		t.Errorf("the message's tool calls counted %d steps, not one each", res.Steps)
	}
}

// Two like tool calls of one message are two steps, each shown, told by
// their own ids; an event carrying one again adds nothing.
func TestTwoLikeToolCallsOfOneMessageAreTwoSteps(t *testing.T) {
	t.Parallel()
	res, events := streamRun(t,
		assistant("msg_1", callOf("toolu_1", "ls")),
		assistant("msg_1", callOf("toolu_1", "ls"), callOf("toolu_2", "ls")),
	)
	if res.Steps != 2 {
		t.Errorf("two like calls counted %d steps", res.Steps)
	}
	called := 0
	for _, e := range events {
		if e.Kind == Called {
			called++
		}
	}
	if called != 2 {
		t.Errorf("two like calls were shown %d times", called)
	}
}

// CR-023-03: an assistant message whose blocks hold no text shows no line
// and is counted once.
func TestAMessageWithNoTextCountsOnceAndShowsNoLine(t *testing.T) {
	res, events := streamRun(t,
		assistant("msg_1", thinking),
		assistant("msg_1", thinking),
	)
	for _, e := range events {
		if e.Kind == Said || e.Kind == Called {
			t.Errorf("a message whose blocks hold no text showed a %q line", e.Kind)
		}
	}
	once := 0
	for _, e := range events {
		if e.Kind == Spent {
			once++
		}
	}
	if once != 1 {
		t.Errorf("a message whose blocks hold no text was counted %d times, not once", once)
	}
	if res.Turns != 1 {
		t.Errorf("a message whose blocks hold no text counted %d turns", res.Turns)
	}
	if res.Usage.In() == 0 {
		t.Error("a message whose blocks hold no text added no usage")
	}
}

// CR-023-04: a run that ends before any assistant message reports no tokens
// and no turns.
func TestARunThatEndsBeforeAnyAssistantMessageReportsNothing(t *testing.T) {
	res, _ := streamRun(t,
		`{"type":"system","subtype":"init","model":"sonnet"}`,
		`{"type":"result","subtype":"success","result":"done","usage":{"input_tokens":99,"cache_read_input_tokens":88,"cache_creation_input_tokens":7,"output_tokens":9}}`,
	)
	if res.Usage.In() != 0 || res.Usage.Output != 0 {
		t.Errorf("a run that ended before any assistant message reports %d tokens in and %d out", res.Usage.In(), res.Usage.Output)
	}
	if res.Turns != 0 {
		t.Errorf("a run that ended before any assistant message reports %d turns", res.Turns)
	}
}
