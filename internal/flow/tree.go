package flow

import (
	"context"
	"os"

	"github.com/igannytskyi/iflow/internal/agent/harness"
	"github.com/igannytskyi/iflow/internal/worktree"
)

// An intent whose estate is a repository is worked in a worktree of its
// own (Config.Worktrees): each unit's agent writes straight into it, on the
// ground it is carried on, so that what the change does is seen, file by
// file, as it is written. The units take it one at a time. Once area 4
// ends it holds the whole change, every unit's candidate on the base, until
// the landing — which frees its branch to commit on and, landed, removes
// it. A worktree with work in it that did not land is never removed.

// intentTree is the intent's worktree and the commit its units start from.
type intentTree struct {
	worktree.Tree
	base string
	// turn is held by the unit working in it.
	turn chan struct{}
}

// openTree opens the intent's worktree, where the run keeps worktrees and
// its estate is a repository; where it cannot be opened, that is said and
// the units are carried in copies of the estate, as where it is not kept.
func (r *Run) openTree(ctx context.Context) {
	if r.cfg.Worktrees == "" || !worktree.Versioned(ctx, r.repo) {
		return
	}
	t := worktree.Of(r.cfg.Worktrees, r.repo, r.slug)
	base, err := worktree.HeadOf(ctx, r.repo)
	if err == nil {
		err = t.Open(ctx)
	}
	if err != nil {
		r.say(4, r.id("SPEC"), "the change is carried in copies of the estate, as its worktree could not be opened: %v", err)
		return
	}
	r.tree = &intentTree{Tree: t, base: base, turn: make(chan struct{}, 1)}
	r.say(4, r.id("SPEC"), "the change is written in its worktree %s, on %s", t.Dir, t.Branch)
}

// workspace is where a unit is carried: the estate at the base with the
// candidates it is carried on laid over it, in the intent's worktree when
// the run has one, else in a copy. done ends the unit's hold on it; the
// worktree keeps what the unit wrote, to be seen, a copy is removed.
func (r *Run) workspace(ctx context.Context, overlays []string) (ws string, done func(), err error) {
	if r.tree == nil {
		ws, err := harness.Snapshot(r.repo, overlays...)
		if err != nil {
			return "", nil, err
		}
		return ws, func() { os.RemoveAll(ws) }, nil
	}
	select {
	case r.tree.turn <- struct{}{}:
	case <-ctx.Done():
		return "", nil, ctx.Err()
	}
	free := func() { <-r.tree.turn }
	if err := r.lay(ctx, overlays); err != nil {
		free()
		return "", nil, err
	}
	return r.tree.Dir, free, nil
}

// lay puts the worktree at the base with overlays laid over it, in order.
func (r *Run) lay(ctx context.Context, overlays []string) error {
	if err := r.tree.Reset(ctx, r.tree.base); err != nil {
		return err
	}
	for _, o := range overlays {
		if _, err := harness.Overlay(o, r.tree.Dir); err != nil {
			return err
		}
	}
	return nil
}

// showChange lays the whole change in the worktree once area 4 has kept a
// candidate of every unit: each, in the plan's order, on the base.
func (r *Run) showChange(ctx context.Context) {
	if r.tree == nil {
		return
	}
	var all []string
	for _, u := range r.units {
		if c := r.cands[u.id]; c != "" {
			all = append(all, c)
		}
	}
	r.tree.turn <- struct{}{}
	defer func() { <-r.tree.turn }()
	if err := r.lay(ctx, all); err != nil {
		r.say(4, r.id("SPEC"), "the whole change could not be laid in its worktree: %v", err)
	}
}

// freeBranch lets the landing commit on the change's branch: the worktree
// stays, showing the change, off it.
func (r *Run) freeBranch(ctx context.Context) {
	if r.tree == nil {
		return
	}
	if err := r.tree.Detach(ctx); err != nil {
		r.say(6, r.id("SPEC"), "the change's worktree could not let its branch go: %v", err)
	}
}

// closeTree removes the worktree of a change that landed: what it showed
// entered the estate, and is committed where the estate is published.
func (r *Run) closeTree(ctx context.Context) {
	if r.tree == nil {
		return
	}
	err := r.tree.Reset(ctx, r.tree.base)
	if err == nil {
		err = r.tree.Remove(ctx)
	}
	if err != nil {
		r.say(6, r.id("SPEC"), "the change's worktree is kept: %v", err)
		return
	}
	r.tree = nil
}
