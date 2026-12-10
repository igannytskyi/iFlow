package rex

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/igannytskyi/iflow/internal/service"
)

// asking is what the pane asking for an act's words says it wants.
var asking = map[string]string{
	"refuse": "Why is it sent back?",
	"fix":    "What is to be mended? It is carried again from its plan.",
	"respec": "How is its specification to change? It is carried again from there.",
}

// Ask is the pane floated to take the person's words for act on the task
// of the change in dir: what the task asks, where it asks, what the words
// are for, and a line typed; Enter does the act with them, an empty line
// does nothing. Either way the floating pane closes.
func Ask(ctx context.Context, c *service.Client, h Here, dir, act string, out io.Writer, in io.Reader) error {
	if q, err := question(ctx, c, dir); err == nil && q != "" {
		fmt.Fprintf(out, "%s\n%s\n\n", paint(magenta+bold, "the task asks"), q)
	}
	fmt.Fprintf(out, "%s\n%s ", paint(bold, asking[act]), paint(dim, "(Enter does it; an empty line does nothing)\n>"))
	line := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(in)
		sc.Scan()
		line <- strings.TrimSpace(sc.Text())
	}()
	select {
	case <-ctx.Done():
		return nil
	case l := <-line:
		if l != "" {
			if err := Act(ctx, c, dir, act, l, out); err != nil {
				return err
			}
		}
	}
	return h.Sink(ctx)
}

// question is what the task of the change in dir asks, "" where nothing.
func question(ctx context.Context, c *service.Client, dir string) (string, error) {
	var b strings.Builder
	err := Act(ctx, c, dir, "question", "", &b)
	return b.String(), err
}
