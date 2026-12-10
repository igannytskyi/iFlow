package rex

import (
	"bytes"
	"context"
	"encoding/base64"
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

// A task's own pane shows its steps, asks its question and takes the
// answer typed in it; how the task stands is told to the terminal as it
// moves — blocked on the question, then done.
func TestATasksOwnPaneAsksAndTellsHowItStands(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dir, err := os.MkdirTemp("/tmp", "iflow-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	change := "/estate/changes/shout"
	socket := filepath.Join(dir, "s.sock")
	l, err := service.Listen(ctx, socket)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		_ = service.New(ctx, service.Config{Maker: makesAsksOnce{dir: change}, Person: "a test"}).Serve(ctx, l)
	}()
	moved := make(chan string, 64)
	c, err := service.Dial(ctx, socket, "a test", func(run string) { moved <- run })
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.Start(ctx, protocol.StartParams{Project: "/estate", Statement: "shout the greeting"}); err != nil {
		t.Fatal(err)
	}
	typed, typing := io.Pipe()
	out := &written{}
	go func() { _ = Status(ctx, c, moved, change, out, typed) }()
	until := func(want string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for !strings.Contains(out.String(), want) {
			if time.Now().After(deadline) {
				t.Fatalf("the pane never said %q:\n%q", want, out.String())
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	until("? Accept the specification?")
	until(programStatus(standingAs{"blocked", "question", "Accept the specification?", 0}))
	_, _ = io.WriteString(typing, "accept\n")
	until("6  landed")
	until("\x1b]7501;state=done:app=iflow:msg=" + base64.StdEncoding.EncodeToString([]byte("landed")) + "\x1b\\")
}

// How a task stands is said as the protocol asks: one line, base64, the
// share of its areas done while it is at work, and nothing a terminal
// would read as the sequence's end.
func TestHowATaskStandsIsSaidAsTheProtocolAsks(t *testing.T) {
	t.Parallel()
	working := service.State{RunDelta: protocol.RunDelta{Steps: []protocol.Step{{Text: "asking the author"}}}}
	working.Areas[1], working.Areas[2], working.Areas[3] = protocol.Done, protocol.Done, protocol.Done
	if got := standing(protocol.Change{}, working, true); got != (standingAs{"working", "", "asking the author", 50}) {
		t.Errorf("a run at work stands as %+v", got)
	}
	failed := service.State{RunDelta: protocol.RunDelta{Finished: true, Outcome: protocol.EndFailed, Error: "it broke"}}
	if got := standing(protocol.Change{}, failed, true); got.state != "error" || got.msg != "it broke" {
		t.Errorf("a failed run stands as %+v", got)
	}
	if got := standing(protocol.Change{State: protocol.Stopped}, service.State{}, false); got.state != "idle" {
		t.Errorf("a stopped change stands as %+v", got)
	}
	seq := programStatus(standingAs{"blocked", "question", "Accept\nthe \x1b\\specification?", 0})
	want := "\x1b]7501;state=blocked:kind=question:app=iflow:progress=0:msg=" + base64.StdEncoding.EncodeToString([]byte("Accept the \\specification?")) + "\x1b\\"
	if seq != want {
		t.Errorf("said %q, not %q", seq, want)
	}
}

// A change no run carries is shown as it stands: its words, its path with
// where it stopped, what it spent, why it stopped, and the last of its
// record.
func TestAStoppedChangeIsShownAsItStands(t *testing.T) {
	t.Parallel()
	var b bytes.Buffer
	describe(&b, protocol.ChangeDoc{
		Change: protocol.Change{Name: "shout", Statement: "shout the greeting", State: protocol.Stopped, Reached: 5, Stopped: 5},
		Costs:  []protocol.Cost{{CostUSD: 0.25}, {CostUSD: 0.5}},
		Record: []protocol.Crossing{
			{N: 1, Stage: "intent", Object: "INT-001", Note: "accepted"},
			{N: 2, Stage: "stopped", Object: "INT-001", Note: "stopped in area 5: the tests do not judge CR-001-01"},
		},
	})
	for _, want := range []string{"shout the greeting", "4 execution ✓", "5 assurance ✗", "6 landing ·", "spent $0.75", "why it stopped:\n  stopped in area 5: the tests do not judge CR-001-01", "1  intent"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("the pane does not show %q:\n%s", want, b.String())
		}
	}
}
