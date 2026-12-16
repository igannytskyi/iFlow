package chat

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/igannytskyi/iflow/internal/agent/llm"
	"github.com/igannytskyi/iflow/internal/tuning"
)

type asking struct{ system, prompt *string }

func (a asking) Name() string { return "asking" }
func (a asking) Ask(_ context.Context, system, prompt string) (string, llm.Usage, error) {
	*a.system, *a.prompt = system, prompt
	return "answer to: " + prompt[strings.LastIndex(prompt, "\n")+1:], llm.Usage{CostUSD: 0.01}, nil
}

type chatting struct{ sent *[]llm.Message }

func (c chatting) Name() string { return "chatting" }
func (c chatting) Ask(context.Context, string, string) (string, llm.Usage, error) {
	panic("a model that chats is asked in turns")
}
func (c chatting) Chat(_ context.Context, msgs []llm.Message, _ []llm.Tool) (llm.Message, llm.Usage, error) {
	*c.sent = msgs
	return llm.Message{Content: "turned"}, llm.Usage{}, nil
}

// speaking is a model that answers every turn with answer.
type speaking struct {
	sent   *[]llm.Message
	answer string
}

func (c speaking) Name() string { return "speaking" }
func (c speaking) Ask(context.Context, string, string) (string, llm.Usage, error) {
	panic("a model that chats is asked in turns")
}
func (c speaking) Chat(_ context.Context, msgs []llm.Message, _ []llm.Tool) (llm.Message, llm.Usage, error) {
	*c.sent = msgs
	return llm.Message{Content: c.answer}, llm.Usage{}, nil
}

// stoppedSaid is how a model answers a stop as it is asked to.
const stoppedSaid = "The last check broke.\n\nWhich way on?\n---\n" +
	"resume | Carry it on |\n" +
	"2. fix | Redo the plan so the check is kept | about $0.40 | keep the check\n" +
	"delete | Throw it all away |\n" +
	"not a way at all"

func askAndWait(t *testing.T, th *Thread, m llm.Model, text string) {
	t.Helper()
	changed := make(chan struct{}, 64)
	if err := th.Ask(context.Background(), m, text, func() { changed <- struct{}{} }); err != nil {
		t.Fatal(err)
	}
	for th.Waiting() {
		<-changed
	}
}

// A task's conversation is kept beside the task and goes on where it was
// left; the model is handed what the task wrote and the conversation so far.
func TestAThreadIsKeptAndGoesOn(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "change.md"), []byte("# Specification — x\n\nmake x"), 0o644); err != nil {
		t.Fatal(err)
	}
	var sys, prompt string
	m := asking{&sys, &prompt}
	th := Open(filepath.Join(dir, File), func() string { return AboutTask(dir, tuning.Chat{}) })
	askAndWait(t, th, m, "first")
	if !strings.Contains(sys, "make x") {
		t.Errorf("the model was not handed the task:\n%s", sys)
	}
	again := Open(filepath.Join(dir, File), th.About)
	if n := len(again.Messages()); n != 2 {
		t.Fatalf("the thread kept %d messages, want 2", n)
	}
	askAndWait(t, again, m, "second")
	if !strings.Contains(prompt, "first") || !strings.Contains(prompt, "answer to: first") {
		t.Errorf("the conversation so far was not handed:\n%s", prompt)
	}
	if c := again.Cost(); c < 0.019 {
		t.Errorf("the thread cost %v", c)
	}
}

func TestAModelThatChatsIsAskedInTurns(t *testing.T) {
	var sent []llm.Message
	th := Open("", nil)
	askAndWait(t, th, chatting{&sent}, "one")
	askAndWait(t, th, chatting{&sent}, "two")
	roles := ""
	for _, m := range sent {
		roles += m.Role[:1]
	}
	if roles != "suau" {
		t.Errorf("turns sent as %q, want system, user, assistant, user", roles)
	}
}

// reading calls read_file once, then answers with what it read.
type reading struct{ turns *int }

func (r reading) Name() string { return "reading" }
func (r reading) Ask(context.Context, string, string) (string, llm.Usage, error) {
	panic("a model that chats is asked in turns")
}
func (r reading) Chat(_ context.Context, msgs []llm.Message, tools []llm.Tool) (llm.Message, llm.Usage, error) {
	*r.turns++
	if last := msgs[len(msgs)-1]; last.Role == "tool" {
		return llm.Message{Content: "it says: " + last.Content}, llm.Usage{CostUSD: 0.01}, nil
	}
	for _, t := range tools {
		if t.Function.Name == "write_file" {
			panic("a conversation was offered a tool that writes")
		}
	}
	var call llm.ToolCall
	call.ID, call.Function.Name, call.Function.Arguments = "1", "read_file", `{"path":"notes.txt"}`
	return llm.Message{ToolCalls: []llm.ToolCall{call}}, llm.Usage{CostUSD: 0.01}, nil
}

// The model reads the repository before it answers, and may only read.
func TestTheModelReadsBeforeItAnswers(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("the secret is 42"), 0o644); err != nil {
		t.Fatal(err)
	}
	turns := 0
	th := Open("", nil)
	th.Ground = func() Ground { return Ground{Dir: root} }
	askAndWait(t, th, reading{&turns}, "what is the secret?")
	got := th.Messages()[1]
	if !strings.Contains(got.Text, "the secret is 42") || turns != 2 || got.Usage.CostUSD < 0.019 {
		t.Errorf("answered %+v after %d turns", got, turns)
	}
}

// streaming hands its answer over in two pieces, and holds the second until
// the test has seen the first.
type streaming struct{ hold chan struct{} }

func (s streaming) Name() string { return "streaming" }
func (s streaming) Ask(context.Context, string, string) (string, llm.Usage, error) {
	panic("a model that streams is asked in turns")
}
func (s streaming) Chat(context.Context, []llm.Message, []llm.Tool) (llm.Message, llm.Usage, error) {
	panic("a model that streams is streamed")
}
func (s streaming) Stream(_ context.Context, _ []llm.Message, _ []llm.Tool, said func(string)) (llm.Message, llm.Usage, error) {
	said("Hel")
	<-s.hold
	said("lo")
	return llm.Message{Content: "Hello"}, llm.Usage{}, nil
}

// An answer is shown as it is written, and kept whole once written.
func TestAnAnswerIsShownAsItIsWritten(t *testing.T) {
	th := Open("", nil)
	m := streaming{hold: make(chan struct{})}
	if err := th.Ask(context.Background(), m, "hi", nil); err != nil {
		t.Fatal(err)
	}
	for th.Partial() != "Hel" {
		runtime.Gosched()
	}
	close(m.hold)
	for th.Waiting() {
		runtime.Gosched()
	}
	if got := th.Messages(); len(got) != 2 || got[1].Text != "Hello" || th.Partial() != "" {
		t.Errorf("kept %+v, partial %q", got, th.Partial())
	}
}

// searching is a model whose server searches the web: it says what it was
// offered, and cites a page.
type searching struct {
	offered *[]llm.Tool
	system  *string
}

func (s searching) Name() string   { return "searching" }
func (s searching) Searches() bool { return true }
func (s searching) Ask(context.Context, string, string) (string, llm.Usage, error) {
	panic("asked in turns")
}
func (s searching) Chat(_ context.Context, msgs []llm.Message, tools []llm.Tool) (llm.Message, llm.Usage, error) {
	*s.offered = tools
	if s.system != nil {
		*s.system = msgs[0].Content
	}
	return llm.Message{Content: "Go 1.27 is the latest [1].", Annotations: []llm.Annotation{
		{Type: "url_citation", URLCitation: &llm.Citation{URL: "https://go.dev/doc/go1.27", Title: "Go 1.27"}}}}, llm.Usage{}, nil
}

// A model whose server searches the web is offered the search, and the
// pages its answer cites are kept with the answer.
func TestAnAnswerKeepsThePagesItCites(t *testing.T) {
	var offered []llm.Tool
	var system string
	th := Open(filepath.Join(t.TempDir(), File), nil)
	askAndWait(t, th, searching{&offered, &system}, "what is the latest Go?")
	if !strings.Contains(system, "You have a tool that searches the web") || !strings.Contains(system, "no longer so") {
		t.Errorf("the model is not told, firmly, that it can search:\n%s", system)
	}
	if len(offered) != 1 || offered[0].Type != "openrouter:web_search" {
		t.Errorf("the search was not offered: %+v", offered)
	}
	msgs := th.Messages()
	if a := msgs[len(msgs)-1]; len(a.Sources) != 1 || a.Sources[0].URL != "https://go.dev/doc/go1.27" {
		t.Errorf("the page cited was not kept: %+v", a)
	}
	again := Open(th.Path, nil)
	if a := again.Messages()[1]; len(a.Sources) != 1 {
		t.Error("the pages cited were not kept on disk")
	}
	if searches(chatting{new([]llm.Message)}) {
		t.Error("a model that cannot search would be offered the search")
	}
}

// stoppedRecord writes a record into dir that ends on a stop.
func stoppedRecord(t *testing.T, dir, note string) {
	t.Helper()
	line := `{"n":1,"at":"2026-11-30","stage":"intent","object":"INT-1","note":"make x"}` + "\n" +
		`{"n":2,"at":"2026-11-30","stage":"stopped","object":"INT-1","note":"` + note + `"}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "record.jsonl"), []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A task that could not go on says why in its conversation, unasked and
// once: the model is handed why it stopped, and only its explanation is
// kept; another screen reading the same conversation takes it in.
func TestATaskThatStoppedSaysWhyInItsConversation(t *testing.T) {
	dir := t.TempDir()
	stoppedRecord(t, dir, "stopped in area 6: the landing's tests failed; it can be resumed from where it stopped")
	stop, ok := StopOf(dir)
	if !ok || stop.N != 2 {
		t.Fatalf("the stop read as %+v, %v", stop, ok)
	}
	path := filepath.Join(dir, File)
	var sent []llm.Message
	screen := Open(path, nil)
	service := Open(path, nil)
	if err := service.Explain(context.Background(), speaking{&sent, stoppedSaid}, stop); err != nil {
		t.Fatal(err)
	}
	if last := sent[len(sent)-1].Content; !strings.Contains(last, "the landing's tests failed") || !strings.Contains(last, "Never use the method's inner words") || !strings.Contains(last, "find out what really happened") {
		t.Errorf("the model was not handed why the task stopped, to say plainly:\n%s", last)
	}
	got := service.Messages()
	want := []Way{{Label: "Carry it on", Act: ActResume}, {Label: "Redo the plan so the check is kept", Act: ActFix, Words: "keep the check", Cost: "about $0.40"}}
	if len(got) != 1 || got[0].Role != "model" || got[0].Text != "The last check broke.\n\nWhich way on?" || got[0].Explains != 2 || !slices.Equal(got[0].Ways, want) {
		t.Fatalf("kept %+v, want the explanation alone, with the ways that can be done", got)
	}
	screen.Reread()
	if !screen.Explained(2) {
		t.Fatal("the screen did not take in the explanation")
	}
	sent = nil
	if err := screen.Explain(context.Background(), chatting{&sent}, stop); err != nil || sent != nil {
		t.Errorf("a stop explained already was explained again (%v)", err)
	}
	askAndWait(t, screen, chatting{&sent}, "and now?")
	screen.Reread()
	if n := len(screen.Messages()); n != 3 {
		t.Errorf("the screen holds %d turns after its own question, want 3", n)
	}
}

// A model that writes no ways leaves its words said whole, and no ways
// it did not offer.
func TestAStopSaidWithoutWaysIsSaidWhole(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	stoppedRecord(t, dir, "stopped in area 6: TestX failed")
	stop, _ := StopOf(dir)
	th := Open(filepath.Join(dir, File), nil)
	var sent []llm.Message
	if err := th.Explain(context.Background(), speaking{&sent, "The tests failed, sorry."}, stop); err != nil {
		t.Fatal(err)
	}
	got := th.Messages()
	if len(got) != 1 || got[0].Text != "The tests failed, sorry." || got[0].Err || len(got[0].Ways) != 0 {
		t.Errorf("kept %+v", got)
	}
}

// What a task asks is put plainly, with ways to answer it, each costed
// from what the task has spent.
func TestAQuestionIsPutPlainlyWithWaysToAnswer(t *testing.T) {
	t.Parallel()
	th := Open(filepath.Join(t.TempDir(), File), nil)
	var sent []llm.Message
	said := "It is written. Does it read right?\n---\naccept | Yes |\nrefuse | No |\nresume | Carry on |"
	if err := th.Brief(context.Background(), speaking{&sent, said}, Question{Key: "1 q", Text: "Accept the specification?", Spent: 0.5, Spending: "specification: $0.50 over 1 piece(s) of work\n"}); err != nil {
		t.Fatal(err)
	}
	if last := sent[len(sent)-1].Content; !strings.Contains(last, "$0.50 so far") || !strings.Contains(last, "specification: $0.50") || !strings.Contains(last, "never free") {
		t.Errorf("the model was not handed what the task spent, to say the ways' costs:\n%s", last)
	}
	got := th.Messages()
	if len(got) != 1 || got[0].Text != "It is written. Does it read right?" || len(got[0].Ways) != 2 || got[0].Ways[1] != (Way{Label: "No", Act: ActRefuse}) {
		t.Errorf("kept %+v", got)
	}
}

// Asked to have something done, the model offers the ways that do it, as
// the task stands, rather than send the person elsewhere; where nothing
// can be done now, an answer is its words alone.
func TestAnAnswerOffersTheWaysThatDoWhatIsAsked(t *testing.T) {
	t.Parallel()
	said := "It can go on.\n---\naccept | Let it go on | about $0.50 |\nresume | Carry on | nothing |"
	var sent []llm.Message
	th := Open("", nil)
	th.Acts = func() []string { return []string{ActAccept, ActRefuse} }
	askAndWait(t, th, speaking{&sent, said}, "ok, do it")
	got := th.Messages()[1]
	if got.Text != "It can go on." || len(got.Ways) != 1 || got.Ways[0].Act != ActAccept || got.Ways[0].Cost != "about $0.50" {
		t.Errorf("answered %+v", got)
	}
	if !strings.Contains(sent[0].Content, "accept: confirms") || strings.Contains(sent[0].Content, "resume: ") {
		t.Errorf("the model was told it may offer:\n%s", sent[0].Content)
	}
	th = Open("", nil)
	askAndWait(t, th, speaking{&sent, "It is at work."}, "how is it?")
	if got := th.Messages()[1]; got.Text != "It is at work." || got.Ways != nil {
		t.Errorf("answered %+v", got)
	}
}

// What was said unasked of an earlier question was true of documents since
// written again: the model asked of the next is not handed it, to repeat
// it, and is told to call wrong only what it finds wrong now. What the
// person said stays.
func TestAQuestionIsReadFromWhatStandsNowNotFromWhatWasSaidBefore(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), File)
	kept := `{"role":"person","text":"merge by squash"}` + "\n" + `{"role":"model","text":"the sixth cannot pass","briefs":"1 q"}` + "\n" +
		`{"role":"model","text":"it ran out of steps","explains":2}` + "\n"
	if err := os.WriteFile(path, []byte(kept), 0o644); err != nil {
		t.Fatal(err)
	}
	var sent []llm.Message
	if err := Open(path, nil).Brief(context.Background(), speaking{&sent, "Right?\n---\naccept | Yes |\nrefuse | No |"}, Question{Key: "2 q", Text: "Accept?"}); err != nil {
		t.Fatal(err)
	}
	var all strings.Builder
	for _, m := range sent {
		all.WriteString(m.Content + "\n")
	}
	got := all.String()
	if strings.Contains(got, "the sixth cannot pass") || strings.Contains(got, "it ran out of steps") {
		t.Errorf("the model was handed what was said of what stood before:\n%s", got)
	}
	if !strings.Contains(got, "merge by squash") || !strings.Contains(got, "as they stand now") {
		t.Errorf("the model was not handed the person's words, or not told to read what stands now:\n%s", got)
	}
}

// The model reading a stop is handed what the task made, what it spent in
// all and by part, and what the checks it stopped on said, and is asked
// what each way costs.
func TestAStopsModelIsHandedWhatTheTaskMade(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	stoppedRecord(t, dir, "stopped in area 4: out of steps")
	stop, _ := StopOf(dir)
	stop.Made, stop.Spent = "+func Shout() {}", 1.25
	stop.Spending, stop.Checks = "execution: $1.00 over 2 piece(s) of work\n", "--- FAIL: TestShout (0.00s)"
	var sent []llm.Message
	if err := Open(filepath.Join(dir, File), nil).Explain(context.Background(), speaking{&sent, stoppedSaid}, stop); err != nil {
		t.Fatal(err)
	}
	if last := sent[len(sent)-1].Content; !strings.Contains(last, "+func Shout() {}") || !strings.Contains(last, "$1.25") || !strings.Contains(last, "Problem:") ||
		!strings.Contains(last, "execution: $1.00") || !strings.Contains(last, "--- FAIL: TestShout") || !strings.Contains(last, "act | label | cost | words") {
		t.Errorf("the model was handed:\n%s", last)
	}
}

// A stop explained in an earlier form is explained again, as asked now.
func TestAStopExplainedInAnEarlierFormIsExplainedAgain(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	stoppedRecord(t, dir, "stopped in area 6: the tests failed")
	stop, _ := StopOf(dir)
	path := filepath.Join(dir, File)
	if err := os.WriteFile(path, []byte(`{"role":"model","text":"old words","explains":2,"form":2}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	th := Open(path, nil)
	if th.Explained(2) {
		t.Fatal("a stop explained in the old form counts as explained")
	}
	var sent []llm.Message
	if err := th.Explain(context.Background(), speaking{&sent, stoppedSaid}, stop); err != nil || sent == nil {
		t.Fatalf("it was not explained again (%v)", err)
	}
	if !th.Explained(2) {
		t.Error("explained again, it does not count")
	}
}

// A person who stopped a task knows why; nothing is explained to them.
func TestAStopByAPersonIsNotExplained(t *testing.T) {
	dir := t.TempDir()
	stoppedRecord(t, dir, "stopped by Illia; it can be resumed from where it stopped")
	if _, ok := StopOf(dir); ok {
		t.Error("a person's stop was taken for a failure")
	}
}
