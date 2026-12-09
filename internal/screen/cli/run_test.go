package cli

import (
	"context"
	"errors"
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

// askingTwice is a run that asks the person the same words twice, as
// assurance does when the change is carried again from admission, and lands
// once both are answered.
type askingTwice struct {
	mu      sync.Mutex
	v       flow.View
	answer  chan bool
	changed func()
}

const sameWords = "Does the change do what only you can judge?"

func (r *askingTwice) Start(ctx context.Context) error {
	for range 2 {
		r.mu.Lock()
		r.v.Question, r.v.Asked = sameWords, r.v.Asked+1
		r.v.Areas[5] = flow.Waiting
		r.mu.Unlock()
		r.changed()
		select {
		case ok := <-r.answer:
			if !ok {
				return errors.New("sent back")
			}
		case <-ctx.Done():
			return ctx.Err()
		}
		r.mu.Lock()
		r.v.Question, r.v.Areas[5] = "", flow.Working
		r.mu.Unlock()
		r.changed()
	}
	r.mu.Lock()
	r.v.Finished, r.v.Areas[6] = true, flow.Done
	r.mu.Unlock()
	return nil
}

func (r *askingTwice) View() flow.View {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.v
}

func (r *askingTwice) Accept()                        { r.answer <- true }
func (r *askingTwice) Refuse(string, []meta.LineNote) { r.answer <- false }

type resumesAskingTwice struct{}

func (resumesAskingTwice) New(protocol.StartParams, func()) (service.Run, error) {
	return nil, errors.New("not here")
}
func (resumesAskingTwice) Resume(dir string, _ []string, changed func()) (service.Run, error) {
	return &askingTwice{v: flow.View{Dir: dir}, answer: make(chan bool), changed: changed}, nil
}
func (resumesAskingTwice) Reopen(string, int, string, []string, func()) (service.Run, error) {
	return nil, errors.New("not here")
}
func (resumesAskingTwice) Describe(context.Context, string) error { return errors.New("not here") }
func (resumesAskingTwice) Choice() protocol.Choice                { return protocol.Choice{Author: "a fake"} }

// A question asked again in the same words is a new question: --accept
// answers it, and the run is not left waiting on an answer it was never
// given.
func TestTheSameQuestionAskedAgainIsAnsweredAgain(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "iflow-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	socket := filepath.Join(dir, "s.sock")
	t.Setenv("IFLOW_SOCKET", socket)
	t.Setenv("HOME", t.TempDir())

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	l, err := service.Listen(ctx, socket)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		_ = service.New(ctx, service.Config{Maker: resumesAskingTwice{}, Person: "a test"}).Serve(ctx, l)
	}()

	var out strings.Builder
	app := &App{Out: &out, Err: &out}
	if code := app.Resume(ctx, []string{"--accept", filepath.Join(dir, "change")}); code != OK {
		t.Fatalf("the run did not land (exit %d):\n%s", code, out.String())
	}
	if n := strings.Count(out.String(), "accepted with --accept"); n != 2 {
		t.Errorf("answered %d of the 2 questions:\n%s", n, out.String())
	}
}
