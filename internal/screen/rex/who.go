package rex

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/igannytskyi/iflow/internal/method/artifact"
)

// Who is the pane of one who of a task — a unit's agent, an area's checks:
// what its console file says, as it is said, in colour — a runner's JSON
// read as what its tests said — each command, its
// output, the tests passing green and failing red, how the command ended —
// and how the who stands told to Rex by the Program Status Protocol: at
// work while a command runs or its task is carried and it speaks, done or
// failed by its last command once the task is no longer carried. The
// file is read every read; a who quiet for quiet while its task is
// carried is told waiting.
func Who(ctx context.Context, file string, read, quiet time.Duration, out io.Writer) error {
	dir := filepath.Dir(filepath.Dir(file)) // <change>/console/<who>.log
	var (
		at   int64
		part []byte
		told string
		r    = &reading{quiet: quiet}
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
					_, _ = io.WriteString(out, r.line(text)+"\n")
				}
			}
		}
		var spoke time.Time
		if st, err := os.Stat(file); err == nil {
			spoke = st.ModTime()
		}
		told = say(out, told, r.standing(artifact.Running(dir), time.Since(spoke)))
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
	}
}

// reading is what a who's console has said so far that tells how it
// stands: the command running, and how the last one ended.
type reading struct {
	running, last string
	failed        bool
	quiet         time.Duration // how long it may say nothing and be at work
}

// The lines a test runner says of a test passed or failed, in the forms
// the common runners print them.
var (
	passes = regexp.MustCompile(`^\s*(ok\s|PASS\b|--- PASS|✓|✔|\d+ passed)`)
	fails  = regexp.MustCompile(`^\s*(FAIL\b|--- FAIL|panic:|✗|✘|\d+ failed|Error:)`)
)

// line is one line of the console, in colour, and what it tells taken.
func (r *reading) line(l string) string {
	switch {
	case strings.HasPrefix(l, "$ "):
		r.running = strings.TrimPrefix(l, "$ ")
		return paint(bold+cyan, l)
	case strings.HasPrefix(l, "— passed"):
		r.last, r.failed, r.running = r.running, false, ""
		return paint(green+bold, l)
	case strings.HasPrefix(l, "— failed"):
		r.last, r.failed, r.running = r.running, true, ""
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

// standing is how the who stands: at work while a command runs, or while
// its task is carried and it spoke lately; once its task is no longer
// carried, failed where its last command failed and done where not.
func (r *reading) standing(carried bool, since time.Duration) standingAs {
	switch {
	case r.running != "" && carried:
		return standingAs{"working", "", r.running, -1}
	case r.running != "":
		return standingAs{"idle", "", "stopped while it ran " + r.running, -1}
	case carried && since < r.quiet:
		return standingAs{"working", "", "", -1}
	case carried:
		return standingAs{"idle", "", "", -1}
	case r.failed:
		return standingAs{"error", "", "failed: " + r.last, -1}
	}
	return standingAs{"done", "", r.last, -1}
}
