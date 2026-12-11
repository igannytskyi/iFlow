package rex

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/igannytskyi/iflow/internal/service"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// NewIntent is the pane floated to ask for a new intent: which project —
// asked only where the service has more than one — and the intent in the
// person's words. Once the service has begun it and it has its folder, its
// tab is made and shown, and the floating pane closes; an empty line
// closes it with nothing begun.
func NewIntent(ctx context.Context, c *service.Client, h Here, moved <-chan string, begins time.Duration, out io.Writer, typed <-chan string) error {
	projects, err := c.Projects(ctx)
	if err != nil {
		return err
	}
	if len(projects) == 0 {
		return fmt.Errorf("the service has no project")
	}
	line := func(ask string) (string, bool) {
		fmt.Fprintf(out, "%s\n> ", ask)
		select {
		case <-ctx.Done():
			return "", false
		case l, ok := <-typed:
			return l, ok && l != ""
		}
	}
	project := projects[0]
	if len(projects) > 1 {
		for i, p := range projects {
			fmt.Fprintf(out, "%s %s %s\n", paint(bold, strconv.Itoa(i+1)), p.Name, paint(dim, p.Path))
		}
		l, ok := line(paint(bold, "Which project? Its number; an empty line closes this."))
		if !ok {
			return nil
		}
		n, err := strconv.Atoi(l)
		if err != nil || n < 1 || n > len(projects) {
			return fmt.Errorf("no project is %q", l)
		}
		project = projects[n-1]
	}
	words, ok := line(paint(bold, "The intent on "+project.Name+", in your words:"))
	if !ok {
		return nil
	}
	run, err := c.Start(ctx, protocol.StartParams{Project: project.Path, Statement: words})
	if err != nil {
		return err
	}
	if err := c.Watch(ctx, run); err != nil {
		return err
	}
	fmt.Fprintln(out, paint(dim, "begun; its tab opens once it has its folder"))
	wait, cancel := context.WithTimeout(ctx, begins)
	defer cancel()
	for {
		if s, ok := c.Run(run); ok && s.Dir != "" {
			return ShowNew(ctx, c, h.CLI, h.Iflow, s.Dir)
		}
		select {
		case <-wait.Done():
			return fmt.Errorf("the intent was begun, and has no folder yet: its tab opens once it has")
		case <-moved:
		}
	}
}

// ShowNew lays out the workbench with the intent just begun in dir, and
// shows its tab.
func ShowNew(ctx context.Context, c *service.Client, r CLI, iflow Program, dir string) error {
	projects, err := c.Projects(ctx)
	if err != nil {
		return err
	}
	shown, _ := Open(projects, "")
	if _, _, err := r.Open(ctx, iflow, shown); err != nil {
		return err
	}
	return r.Show(ctx, TabsOf(shown)[dir])
}
