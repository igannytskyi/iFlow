package flow

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/igannytskyi/iflow/internal/agent/llm"
	"github.com/igannytskyi/iflow/internal/estate"
	"github.com/igannytskyi/iflow/internal/method/gate"
)

// signalling is a model that says when the planner is first asked.
type signalling struct {
	stubModel
	once    sync.Once
	planned chan struct{}
}

func (s *signalling) Ask(ctx context.Context, system, prompt string) (string, llm.Usage, error) {
	if system == plannerSystem {
		s.once.Do(func() { close(s.planned) })
	}
	return s.stubModel.Ask(ctx, system, prompt)
}

// While the person reads the specification, its plan is drafted: the
// planner is asked before the person accepts, and what it drafted is the
// plan the task is carried by.
func TestThePlanIsDraftedWhileThePersonReads(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	est := estate.NewLocal()
	m := &signalling{stubModel: stubModel{answer: spec}, planned: make(chan struct{})}
	cfg := Config{Model: m, Executor: stubExecutor{files: map[string]string{
		"shout_test.go":     "package greet\n\nimport \"testing\"\n\nfunc TestShout(t *testing.T) {\n\tif Shout(\"a\") != \"HELLO, A\" {\n\t\tt.Fatal()\n\t}\n}\n",
		"greet.go":          "package greet\n\nimport \"strings\"\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n\nfunc Shout(n string) string { return strings.ToUpper(Greet(n)) }\n",
		"declared greet.go": "package greet\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n\nfunc Shout(n string) string { return \"\" }\n",
	}}, Estate: est, Gate: gate.New(est), Person: "a test"}
	var (
		mu          sync.Mutex
		aheadOfThem bool
		run         *Run
	)
	run = New(cfg, repo, "make it possible to shout the greeting", func() {
		v := run.View()
		if v.Question == "" {
			return
		}
		if v.Areas[1] != Waiting {
			go run.Accept()
			return
		}
		go func() {
			select {
			case <-m.planned:
				mu.Lock()
				aheadOfThem = true
				mu.Unlock()
			case <-time.After(10 * time.Second):
			}
			run.Accept()
		}()
	})
	if err := run.Start(context.Background()); err != nil {
		t.Fatalf("the task stopped: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !aheadOfThem {
		t.Error("the planner was not asked while the person read the specification")
	}
	if v := run.View(); v.Areas[6] != Done {
		t.Errorf("the task did not land: %v", v.Areas)
	}
}
