package rex

import (
	"context"
	"fmt"
	"io"

	"github.com/igannytskyi/iflow/internal/service"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// Acts are what Rex's palette does to a task, each as the chat's command
// of the same name: question says what the task asks, "" where nothing.
var Acts = []string{"question", "accept", "refuse", "fix", "respec", "resume", "stop"}

// Act does act to the task of the change in dir, with text where it takes
// it, as the chat would: what Rex's palette runs, on any device.
func Act(ctx context.Context, c *service.Client, dir, act, text string, out io.Writer) error {
	t := &talking{c: c, dir: dir, ref: protocol.ChatRef{Project: projectOf(dir), Dir: dir}, out: out, mine: map[string]int{}}
	run, err := carrying(ctx, c, dir)
	if err != nil {
		return err
	}
	if run != "" {
		if err := c.Watch(ctx, run); err != nil {
			return err
		}
		t.run = run
	}
	if act == "question" {
		if s, ok := c.Run(run); run != "" && ok && !s.Finished {
			fmt.Fprint(out, s.Question)
		}
		return nil
	}
	t.command(ctx, "/"+act+" "+text)
	return nil
}
