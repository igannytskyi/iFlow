package llm

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
)

// counting answers each question with how many it has been asked.
type counting struct{ n *int }

func (c counting) Name() string { return "counting" }
func (c counting) Ask(context.Context, string, string) (string, Usage, error) {
	*c.n++
	return fmt.Sprint(*c.n), Usage{Output: 1, CostUSD: 0.01}, nil
}
func (c counting) Chat(_ context.Context, msgs []Message, _ []Tool) (Message, Usage, error) {
	*c.n++
	return Message{Role: "assistant", Content: fmt.Sprint(*c.n), ToolCalls: []ToolCall{{ID: "1"}}}, Usage{}, nil
}

// A tape replays every answer to who asked it, the how-manieth time they
// asked, whatever order the askers come in; a question it has no answer
// for is said to be off the tape.
func TestATapeReplaysWhatWasRecorded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run.jsonl")
	rec, err := Record(path)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	m := rec.Taped(counting{&n}, "counting")
	chat := rec.TapedChat(counting{&n})
	author, unit := Within(context.Background(), "author"), Within(context.Background(), "unit WU-1")
	a1, _, _ := m.Ask(author, "s", "p")
	u1, _, _ := chat.Chat(unit, nil, nil)
	a2, _, _ := m.Ask(author, "s", "p")
	if err := rec.Close(); err != nil {
		t.Fatal(err)
	}

	play, err := Replay(path)
	if err != nil {
		t.Fatal(err)
	}
	m, chat = play.Taped(nil, "counting"), play.TapedChat(counting{&n})
	before := n
	// Asked in another order: each answer still goes to who asked it.
	if got, _, _ := chat.Chat(unit, nil, nil); got.Content != u1.Content || len(got.ToolCalls) != 1 {
		t.Errorf("the unit was answered %+v, not %+v", got, u1)
	}
	if got, u, _ := m.Ask(author, "other", "prompt"); got != a1 || u.CostUSD != 0.01 {
		t.Errorf("the author's first question was answered %q, not %q", got, a1)
	}
	if got, _, _ := m.Ask(author, "s", "p"); got != a2 {
		t.Errorf("the author's second question was answered %q, not %q", got, a2)
	}
	if n != before {
		t.Error("a model was asked during a replay")
	}
	if _, _, err := m.Ask(author, "s", "p"); !errors.Is(err, ErrOffTape) {
		t.Errorf("a question the tape has no answer for was answered: %v", err)
	}
}

// A check's run is recorded on the tape as an answer is, and replayed
// without running where the command is the same: a test that measures time
// cannot make a replay go otherwise than the run it was recorded in. One
// the tape does not hold, or under another command, is run.
func TestATapeReplaysWhatAChecksRunSaid(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run.jsonl")
	rec, err := Record(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := WithTape(Within(context.Background(), "unit WU-1"), rec)
	if TapeIn(ctx) != rec {
		t.Fatal("the tape is not carried")
	}
	runs := 0
	run := func(passed bool, said string) func() (bool, string) {
		return func() (bool, string) { runs++; return passed, said }
	}
	TapeIn(ctx).Ran(ctx, "go test ./...", run(false, "FAIL: TestFrame took too long"))
	TapeIn(ctx).Ran(ctx, "go test ./...", run(true, "ok"))
	if err := rec.Close(); err != nil {
		t.Fatal(err)
	}

	play, err := Replay(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx = WithTape(Within(context.Background(), "unit WU-1"), play)
	runs = 0
	if ok, said := play.Ran(ctx, "go test ./...", run(true, "ok on a quiet machine")); ok || said != "FAIL: TestFrame took too long" {
		t.Errorf("the first run replayed as %v %q", ok, said)
	}
	if ok, _ := play.Ran(ctx, "go test -run X ./...", run(true, "ran")); !ok || runs != 1 {
		t.Errorf("a run under another command was not run: %v, %d runs", ok, runs)
	}
	if _, said := play.Ran(ctx, "go test ./...", run(true, "ran again")); said != "ran again" || runs != 2 {
		t.Errorf("a run the tape does not hold was not run: %q", said)
	}
}
