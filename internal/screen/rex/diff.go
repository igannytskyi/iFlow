package rex

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// Diff is the pane of what a task changes in its project: each file, how
// many lines it adds and takes away, and its unified diff, in colour,
// drawn again as the task changes it.
func Diff(ctx context.Context, w Watch, dir string, out io.Writer) error {
	s := &screen{out: out}
	for {
		files, err := w.C.ChangeDiff(ctx, dir)
		if err == nil {
			s.show(diffed(files))
		}
		if !w.next(ctx) {
			return nil
		}
	}
}

// diffed is files as the pane draws them.
func diffed(files []protocol.FileDiff) string {
	var b strings.Builder
	if len(files) == 0 {
		return paint(dim, "nothing is changed yet\n")
	}
	added, removed := 0, 0
	for _, f := range files {
		added += f.Added
		removed += f.Removed
	}
	fmt.Fprintf(&b, "%s  %s %s\n", paint(bold, fmt.Sprintf("%d file(s)", len(files))), paint(green, fmt.Sprintf("+%d", added)), paint(red, fmt.Sprintf("−%d", removed)))
	for _, f := range files {
		fmt.Fprintf(&b, "  %s %s %s\n", f.Path, paint(green, fmt.Sprintf("+%d", f.Added)), paint(red, fmt.Sprintf("−%d", f.Removed)))
	}
	for _, f := range files {
		note := ""
		if f.New {
			note = paint(dim, " (new)")
		}
		fmt.Fprintf(&b, "\n%s%s\n", paint(bold+inverse, " "+f.Path+" "), note)
		for _, line := range strings.Split(strings.TrimRight(f.Unified, "\n"), "\n") {
			switch {
			case strings.HasPrefix(line, "+++"), strings.HasPrefix(line, "---"):
				line = paint(dim, line)
			case strings.HasPrefix(line, "@@"):
				line = paint(cyan, line)
			case strings.HasPrefix(line, "+"):
				line = paint(green, line)
			case strings.HasPrefix(line, "-"):
				line = paint(red, line)
			}
			fmt.Fprintln(&b, line)
		}
	}
	return b.String()
}
