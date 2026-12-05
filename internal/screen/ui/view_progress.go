package ui

import (
	"github.com/igannytskyi/iflow/internal/screen/workspace"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// A task is shown in three windows: across the top its progress, the six
// phases as one line of steps, each with how it stands, what it took and
// cost; under it the phase chosen, as a window of its own — the
// specification, the plan, the execution with each unit's agent beside
// what it changed, the verdicts, what landed — and beside that what the
// task has cost. The phase's window follows the phase the task is in, or
// the one waiting on the person, until the person clicks another step.

// costRows is what the task has cost: the money and the time, by agent
// and by what each was handed.
func (u *UI) costRows(p *project, s shown) []W { return u.statsRows(p, s, true) }

// phaseOf is the phase shown in its window: the one the task waits on the
// person in, or else the one chosen — which follows the task while the
// person has not chosen another.
func (u *UI) phaseOf(p *project, s shown) int {
	// The phase that asks is shown, until the person chooses another while
	// it asks.
	if s.live && s.v.Question != "" && p.lookedAway != s.v.Question {
		n := 1 // the question is the specification's, unless a phase after it asks
		for a := 2; a <= 6; a++ {
			if s.status[a] == protocol.Waiting {
				n = a
			}
		}
		return n
	}
	return max(1, min(p.area, 6))
}

// itemOf is the change's first item of kind, or nil.
func itemOf(c *workspace.Change, kind string) *workspace.Item {
	if c == nil {
		return nil
	}
	for _, it := range c.Items {
		if it.Kind == kind {
			return it
		}
	}
	return nil
}
