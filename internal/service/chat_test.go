package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/igannytskyi/iflow/internal/agent/chat"
	"github.com/igannytskyi/iflow/internal/agent/llm"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// answers says the same words to whatever it is asked.
type answers string

func (a answers) Name() string { return "answers" }
func (a answers) Ask(context.Context, string, string) (string, llm.Usage, error) {
	return string(a), llm.Usage{Model: "answers"}, nil
}

// A task that could not go on, and that nothing carries, says why in its
// conversation when a screen opens it — once, however often it is opened;
// one a person stopped does not.
func TestAStoppedTaskIsExplainedWhenItsConversationIsOpened(t *testing.T) {
	t.Parallel()
	project := t.TempDir()
	dir := filepath.Join(project, "changes", "x")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	record := `{"n":1,"at":"2026-11-30","stage":"intent","object":"INT-1","note":"make x"}` + "\n" +
		`{"n":2,"at":"2026-11-30","stage":"stopped","object":"INT-1","note":"stopped in area 6: the landing's tests failed"}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "record.jsonl"), []byte(record), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	s := New(ctx, Config{Maker: fakeMaker{}, Model: func() llm.Model { return answers("the landing's tests failed; resume it") }})
	r := protocol.ChatRef{Project: project, Dir: dir}
	s.explainStopped(r)
	s.explainStopped(r)
	got := state(r, s.talk.thread(r))
	if len(got.Messages) != 1 || got.Messages[0].Role != "model" || got.Messages[0].Model != "answers" {
		t.Fatalf("the conversation holds %+v, want the one explanation, by its model", got.Messages)
	}
}

// A turn written unasked in an earlier form is not shown; what the person
// and the model said when asked is.
func TestATurnWrittenUnaskedInAnEarlierFormIsNotShown(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	kept := `{"role":"model","text":"old jargon","explains":2,"form":2}` + "\n" +
		`{"role":"person","text":"why?"}` + "\n" +
		`{"role":"model","text":"because"}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, chat.File), []byte(kept), 0o644); err != nil {
		t.Fatal(err)
	}
	s := state(protocol.ChatRef{Dir: dir}, chat.Open(filepath.Join(dir, chat.File), nil))
	var texts []string
	for _, m := range s.Messages {
		texts = append(texts, m.Text)
	}
	if strings.Join(texts, "|") != "why?|because" {
		t.Errorf("shown %v", texts)
	}
}

// A stop's model is handed what each part of the work spent and what the
// checks it stopped on said, as the change keeps them.
func TestAStopIsReadWithItsSpendingByPartAndItsChecks(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, c := range []artifact.Cost{{Area: 4, What: "execution of WU-1", CostUSD: 0.25}, {Area: 4, What: "execution of WU-2", CostUSD: 0.5}, {Area: 2, What: "plan", CostUSD: 0.125}} {
		if err := artifact.AppendCost(dir, c); err != nil {
			t.Fatal(err)
		}
	}
	if err := artifact.KeepChecks(dir, "$ go test ./...\n--- FAIL: TestShout"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	s := New(ctx, Config{Maker: fakeMaker{}})
	got := s.made(dir, chat.Stop{N: 2})
	if got.Spent != 0.875 || got.Spending != "plan: $0.12 over 1 piece(s) of work\nexecution: $0.75 over 2 piece(s) of work\n" || got.Checks != "$ go test ./...\n--- FAIL: TestShout" {
		t.Errorf("read as %+v", got)
	}
}
