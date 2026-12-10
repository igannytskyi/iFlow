package rex

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/igannytskyi/iflow/internal/service"
)

// Watch is what a pane watches a task by: the service, a channel told
// each move of a run or a conversation the pane watches, and how often it
// looks again without being told — for a run begun elsewhere, and for
// what the service does not tell.
type Watch struct {
	C     *service.Client
	Moved <-chan string
	Every time.Duration
}

// next waits for a move, the next look, or ctx's end, and says which.
func (w Watch) next(ctx context.Context) bool {
	t := time.NewTimer(w.Every)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-w.C.Done():
		return false
	case <-w.Moved:
	case <-t.C:
	}
	return true
}

// projectOf is the project a change's folder is of: <project>/changes/<name>.
func projectOf(dir string) string { return filepath.Dir(filepath.Dir(dir)) }

// The colours and weights a pane writes with, as every terminal reads them.
const (
	reset   = "\x1b[0m"
	bold    = "\x1b[1m"
	dim     = "\x1b[2m"
	red     = "\x1b[31m"
	green   = "\x1b[32m"
	yellow  = "\x1b[33m"
	blue    = "\x1b[34m"
	magenta = "\x1b[35m"
	cyan    = "\x1b[36m"
	inverse = "\x1b[7m"
)

// paint is s in the colour given.
func paint(colour, s string) string { return colour + s + reset }

// screen redraws a pane whole, where what it shows has changed: the
// screen cleared, the scrollback kept for what was before.
type screen struct {
	out  io.Writer
	last string
}

func (s *screen) show(text string) {
	if text == s.last {
		return
	}
	s.last = text
	fmt.Fprint(s.out, "\x1b[H\x1b[2J\x1b[3J"+text)
}

// clip is s cut to n runes, an ellipsis where it was cut.
func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}
