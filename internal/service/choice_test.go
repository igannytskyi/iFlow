package service

import (
	"context"
	"testing"

	"github.com/igannytskyi/iflow/internal/agent/llm"
	"github.com/igannytskyi/iflow/internal/flow"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

func TestAScreenIsToldWhatARunIsCarriedWith(t *testing.T) {
	t.Parallel()
	c, _, _ := serve(t)
	got, err := c.Choice(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if want := (protocol.Choice{Author: "a fake"}); got != want {
		t.Errorf("Choice() = %+v, want %+v", got, want)
	}
}

func TestTheFlowMakerSaysItsChoice(t *testing.T) {
	t.Parallel()
	m := FlowMaker{Config: func() (flow.Config, string) {
		return flow.Config{Model: llm.ClaudeCode{Model: "opus"}, BudgetUSD: 3, Person: "a test"}, "planner: no key"
	}}
	got := m.Choice()
	want := protocol.Choice{Author: llm.ClaudeCode{Model: "opus"}.Name(), BudgetUSD: 3, Person: "a test", Problems: "planner: no key"}
	if got != want {
		t.Errorf("Choice() = %+v, want %+v", got, want)
	}
	if got := (FlowMaker{Config: func() (flow.Config, string) { return flow.Config{}, "" }}).Choice(); got.Author != "" {
		t.Errorf("with no model, Choice().Author = %q, want empty", got.Author)
	}
}
