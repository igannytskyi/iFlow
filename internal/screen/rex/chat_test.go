package rex

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/igannytskyi/iflow/internal/flow"
	"github.com/igannytskyi/iflow/internal/method/meta"
	"github.com/igannytskyi/iflow/internal/service"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// asksOnce is a run carrying a change in dir: it asks one question and
// lands on the answer.
type asksOnce struct {
	mu      sync.Mutex
	v       flow.View
	answer  chan bool
	changed func()
}

func (r *asksOnce) Start(ctx context.Context) error {
	r.mu.Lock()
	r.v.Steps = append(r.v.Steps, flow.Step{Area: 1, Text: "asking the author"})
	r.v.Areas[1], r.v.Question, r.v.Asked = flow.Waiting, "Accept the specification?", 1
	r.mu.Unlock()
	r.changed()
	select {
	case <-r.answer:
	case <-ctx.Done():
		return ctx.Err()
	}
	r.mu.Lock()
	r.v.Question = ""
	for n := 1; n <= 6; n++ {
		r.v.Areas[n] = flow.Done
	}
	r.v.Steps = append(r.v.Steps, flow.Step{Area: 6, Text: "landed"})
	r.mu.Unlock()
	return nil
}

func (r *asksOnce) View() flow.View {
	r.mu.Lock()
	defer r.mu.Unlock()
	v := r.v
	v.Steps = append([]flow.Step(nil), r.v.Steps...)
	return v
}
func (r *asksOnce) Accept()                        { r.answer <- true }
func (r *asksOnce) Refuse(string, []meta.LineNote) { r.answer <- false }

// makesAsksOnce makes runs that write their change in dir.
type makesAsksOnce struct{ dir string }

func (m makesAsksOnce) New(p protocol.StartParams, changed func()) (service.Run, error) {
	return &asksOnce{v: flow.View{Repo: p.Project, Statement: p.Statement, Dir: m.dir}, answer: make(chan bool), changed: changed}, nil
}
func (makesAsksOnce) Resume(string, []string, func()) (service.Run, error) {
	return nil, errors.New("no")
}
func (makesAsksOnce) Reopen(string, int, string, []string, func()) (service.Run, error) {
	return nil, errors.New("no")
}
func (makesAsksOnce) Describe(context.Context, string) error { return errors.New("not here") }
func (makesAsksOnce) Choice() protocol.Choice                { return protocol.Choice{Author: "a double"} }

// written is what a pane printed, read while it prints.
type written struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (w *written) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}

func (w *written) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.String()
}

// serving is a service carrying runs made by maker, and a client of it
// whose moves are told on moved: what a pane watches a task by.
func serving(t *testing.T, ctx context.Context, maker service.Maker) Watch {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "iflow-") // a socket's path is short
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	socket := filepath.Join(dir, "s.sock")
	l, err := service.Listen(ctx, socket)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		_ = service.New(ctx, service.Config{Maker: maker, Person: "a test"}).Serve(ctx, l)
	}()
	moved := make(chan string, 64)
	c, err := service.Dial(ctx, socket, "a test", func(what string) {
		select {
		case moved <- what:
		default:
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return Watch{C: c, Moved: moved, Every: 10 * time.Millisecond}
}

// until waits for out to say want, and fails the test where it never does.
func until(t *testing.T, out *written, want string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(out.String(), want) {
		if time.Now().After(deadline) {
			t.Fatalf("the pane never said %q:\n%q", want, out.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// A way on is offered with its cost, where it has one, and chosen by its
// number; one that takes the person's words asks for them first, and is
// done with them.
func TestAWayOnIsChosenByItsNumber(t *testing.T) {
	t.Parallel()
	out := &bytes.Buffer{}
	tk := &talking{out: out, mine: map[string]int{}}
	tk.offer([]protocol.Way{{Label: "Yes", Act: "accept", Cost: "nothing"}, {Label: "Send it back", Act: "refuse"}})
	if !strings.Contains(plain(out.String()), "  1 Yes · nothing\n") || !strings.Contains(plain(out.String()), "  2 Send it back\n") {
		t.Fatalf("the ways were offered as %q", plain(out.String()))
	}
	tk.command(context.Background(), "2")
	if !strings.Contains(out.String(), "In a line, why?") || len(tk.mine) != 0 {
		t.Fatalf("a way that takes words did not ask for them: %q", out.String())
	}
	tk.command(context.Background(), "too loud")
	if !strings.Contains(out.String(), "— Send it back") || !strings.Contains(out.String(), "/refuse needs a question asked") || len(tk.mine) != 0 {
		t.Errorf("the way was not done with the words: %q", out.String())
	}
	if tk.ways != nil || tk.wording != nil {
		t.Error("the ways stand once one is taken")
	}
}

// The parts of what the model says are begun with their names in bold.
func TestThePartsOfAnAnalysisAreHeaded(t *testing.T) {
	t.Parallel()
	got := headed("Problem: it is not checked.\nCause: no time.\nMy advice: carry on.")
	if !strings.Contains(got, paint(bold, "Problem:")+" it is not checked.") || !strings.Contains(got, paint(bold, "My advice:")) || plain(got) != "Problem: it is not checked.\nCause: no time.\nMy advice: carry on." {
		t.Errorf("headed as %q", got)
	}
}

// The chat asks the task's question, telling Rex once that the person is
// needed, takes the command typed to answer it, telling Rex the need is
// gone, and says how the run ended.
func TestTheChatAsksTheTasksQuestionAndTakesTheAnswer(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	change := filepath.Join(t.TempDir(), "estate", "changes", "shout")
	if err := os.MkdirAll(change, 0o755); err != nil {
		t.Fatal(err)
	}
	w := serving(t, ctx, makesAsksOnce{dir: change})
	if _, err := w.C.Start(ctx, protocol.StartParams{Project: projectOf(change), Statement: "shout the greeting"}); err != nil {
		t.Fatal(err)
	}
	typed, typing := io.Pipe()
	out := &written{}
	go func() { _ = Chat(ctx, w, change, out, Lines(ctx, typed)) }()
	until(t, out, "It waits for your answer.")
	blocked := programStatus(standingAs{"blocked", "question", "shout: " + waitingSaid, -1})
	until(t, out, blocked)
	_, _ = io.WriteString(typing, "/refuse\n")
	until(t, out, "/refuse needs a question asked, and why")
	_, _ = io.WriteString(typing, "/accept\n")
	until(t, out, "— landed")
	if n := strings.Count(out.String(), blocked); n != 1 {
		t.Errorf("Rex was told %d times that the person is needed", n)
	}
	until(t, out, programStatus(standingAs{"clear", "", "", -1}))
}

// A command the chat does not know is said to be none, and not sent to
// the model.
func TestACommandTheChatDoesNotKnowIsSaidToBeNone(t *testing.T) {
	t.Parallel()
	out := &bytes.Buffer{}
	tk := &talking{out: out, mine: map[string]int{}}
	tk.command(context.Background(), "/mend the tests")
	if !strings.Contains(out.String(), "/mend is no command") || len(tk.mine) != 0 {
		t.Errorf("the chat said %q, and sent %v", out.String(), tk.mine)
	}
}
