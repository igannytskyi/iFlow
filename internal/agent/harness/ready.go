package harness

import (
	"context"
	"fmt"
	"os/exec"

	"github.com/igannytskyi/iflow/internal/agent/llm"
)

// Ready says whether the program is installed where it is run from.
func (c ClaudeCode) Ready(context.Context) error {
	if _, err := exec.LookPath(c.binary()); err != nil {
		return fmt.Errorf("%s: the program %s is not installed where the framework runs", c.Name(), c.binary())
	}
	return nil
}

// Ready says whether its model can be asked.
func (o Oneshot) Ready(ctx context.Context) error { return ready(ctx, o.Model) }

// Ready says whether its model can be asked.
func (l Loop) Ready(ctx context.Context) error { return ready(ctx, l.Model) }

// Ready says whether both rungs can be carried out.
func (l Ladder) Ready(ctx context.Context) error {
	for _, e := range []any{l.First, l.Then} {
		if err := ready(ctx, e); err != nil {
			return err
		}
	}
	return nil
}

// ready asks x whether it can be used, where it can say.
func ready(ctx context.Context, x any) error {
	if r, ok := x.(llm.Readier); ok && r != nil {
		return r.Ready(ctx)
	}
	return nil
}
