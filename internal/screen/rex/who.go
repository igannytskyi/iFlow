package rex

import (
	"bytes"
	"context"
	"io"
	"os"
	"regexp"
	"strings"
	"time"
)

// Who is the pane of one who of a task — a unit's agent, an area's checks:
// what its console file says, as it is said, in colour — a runner's JSON
// read as what its tests said — each command, its
// output, the tests passing green and failing red, how the command
// ended. It tells Rex nothing of how the who stands: what needs the
// person is told once, by the pane of the area that waits. The file is
// read every read.
func Who(ctx context.Context, file string, read time.Duration, out io.Writer) error {
	var (
		at   int64
		part []byte
	)
	tick := time.NewTicker(read)
	defer tick.Stop()
	for {
		if b, err := os.ReadFile(file); err == nil && int64(len(b)) > at {
			chunk := append(part, b[at:]...)
			at = int64(len(b))
			lines := bytes.Split(chunk, []byte("\n"))
			part = append([]byte(nil), lines[len(lines)-1]...)
			for _, l := range lines[:len(lines)-1] {
				if text, kept := said(string(l)); kept {
					_, _ = io.WriteString(out, coloured(text)+"\n")
				}
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
	}
}

// The lines a test runner says of a test passed or failed, in the forms
// the common runners print them.
var (
	passes = regexp.MustCompile(`^\s*(ok\s|PASS\b|--- PASS|✓|✔|\d+ passed)`)
	fails  = regexp.MustCompile(`^\s*(FAIL\b|--- FAIL|panic:|✗|✘|\d+ failed|Error:)`)
)

// coloured is one line of the console, in colour.
func coloured(l string) string {
	switch {
	case strings.HasPrefix(l, "$ "):
		return paint(bold+cyan, l)
	case strings.HasPrefix(l, "— passed"):
		return paint(green+bold, l)
	case strings.HasPrefix(l, "— failed"):
		return paint(red+bold, l)
	case strings.HasPrefix(l, "› "):
		return paint(yellow, l)
	case strings.HasPrefix(l, "  ← "), strings.HasPrefix(l, "  in "), strings.HasPrefix(l, "=== RUN"):
		return paint(dim, l)
	case strings.HasPrefix(l, "  ✗ "), fails.MatchString(l):
		return paint(red, l)
	case passes.MatchString(l):
		return paint(green, l)
	}
	return l
}
