package flow

import (
	"context"
	"fmt"

	"github.com/igannytskyi/iflow/internal/agent/harness"
	"github.com/igannytskyi/iflow/internal/agent/llm"
)

// study has m take a decision of area — the specification, the plan — and
// reads its answer into into. A model that holds a conversation studies
// the estate first, by its graph and then its files, as far as the
// decision needs (harness.Study), calling reads tools at most (its bound
// when 0); any other is asked once, with what it is
// handed. The answer, what it cost, and the turns it took.
func (r *Run) study(ctx context.Context, area int, m llm.Model, system, prompt string, into any, among map[string][]string, reads int) (string, llm.Usage, int, error) {
	c, ok := chatter(m)
	if !ok {
		answer, u, err := llm.AskJSONOf(ctx, m, system, prompt, into, among)
		return answer, u, 1, err
	}
	repo := r.cfg.Estate.Repo(r.repo)
	study := harness.Study{Dir: r.repo, Graph: estateGraph{repo: repo, root: r.repo}, System: system, Prompt: prompt, BudgetUSD: r.studyBudget(), MaxSteps: reads}
	turns := 0
	answer, u, _, err := study.Run(ctx, c, func(e harness.Event) {
		switch e.Kind {
		case harness.Spent:
			turns++
		case harness.Called:
			r.say(area, "", "reading the estate: %s %s", e.Tool, e.Detail)
		}
	})
	if err != nil {
		return answer, u, turns, err
	}
	if err := llm.JSON(answer, into); err != nil {
		return answer, u, turns, fmt.Errorf("%w: %w", llm.ErrUnreadable, err)
	}
	return answer, u, turns, nil
}

// mendReads is how many tools a study calls when it mends what it wrote —
// after a review, or a check that refused it: the estate was studied for
// the first answer, and what is mended is named.
const mendReads = 4

// mending is how many tools a study may call: few when it mends what was
// written before, the study's own bound when it writes afresh.
func mending(afterReview, again bool) int {
	if afterReview || again {
		return mendReads
	}
	return 0
}

// chatter is m as a model that holds a conversation, where it is one.
func chatter(m llm.Model) (harness.Chatter, bool) {
	c, ok := m.(harness.Chatter)
	if t, taped := m.(interface{ Chats() bool }); taped && !t.Chats() {
		ok = false // a tape around a model that holds no conversation
	}
	return c, ok
}

// freeForm says m's answer is shaped by nothing but what it is asked: it is
// studied in a conversation, or asked with no schema. Only then can it be
// asked to mend by answering what it changes alone — a strict schema has
// every key written, and what it leaves would come back emptied.
func freeForm(m llm.Model) bool {
	if _, ok := chatter(m); ok {
		return true
	}
	_, shaped := m.(llm.Shaped)
	return !shaped
}

// studyFraction is how much of a change's budget one decision may spend
// reading the code before it answers: deciding is a small part of doing.
const studyFraction = 0.15

// studyBudget is what one decision — a specification, a plan — may spend on
// reading, of what is left of the change's budget.
func (r *Run) studyBudget() float64 {
	if r.cfg.BudgetUSD <= 0 {
		return 0
	}
	return min(r.left(), r.cfg.BudgetUSD*studyFraction)
}
