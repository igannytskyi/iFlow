package rex

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/igannytskyi/iflow/internal/service"
)

// carrying is the run the service carries the change in dir with, the
// latest where there were several; "" where none does.
func carrying(ctx context.Context, c *service.Client, dir string) (string, error) {
	runs, err := c.Runs(ctx)
	if err != nil {
		return "", err
	}
	for _, r := range slices.Backward(runs) {
		if r.Dir == dir && !r.Finished {
			return r.Run, nil
		}
	}
	return "", nil
}

// areaNames are the areas of the path, by their number.
var areaNames = [7]string{1: "intent", 2: "plan", 3: "admission", 4: "execution", 5: "assurance", 6: "landing"}

// standingAs is how a task stands, as the protocol names it: its state;
// kind, what it is blocked on; msg, one line of what it does or waits for;
// progress, the share of its areas done, from 0 to 100, or -1 where none
// is said.
type standingAs struct {
	state, kind, msg string
	progress         int
}

// say tells the terminal how the task stands, where it stands otherwise
// than it was last told, and gives what it told.
func say(out io.Writer, told string, s standingAs) string {
	seq := programStatus(s)
	if seq != told {
		_, _ = io.WriteString(out, seq)
	}
	return seq
}

// programStatus is how a program stands, said by the Program Status
// Protocol (OSC 7501): state, with kind where it is blocked, how far it
// is, and one line of what it does or waits for, base64 as the protocol
// asks. A terminal
// that does not know the sequence ignores it, as it does every OSC it does
// not know. The line is one line, with no control character, and within
// the protocol's bound.
func programStatus(s standingAs) string {
	const most = 2048 // the protocol's bound on the decoded line, in bytes
	line := strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if r < 0x20 || (r >= 0x7f && r <= 0x9f) {
			return ' '
		}
		return r
	}, s.msg)), " ")
	for len(line) > most {
		_, size := utf8.DecodeLastRuneInString(line)
		line = line[:len(line)-size]
	}
	pairs := []string{"state=" + s.state}
	if s.kind != "" {
		pairs = append(pairs, "kind="+s.kind)
	}
	pairs = append(pairs, "app=iflow")
	if s.progress >= 0 && (s.state == "working" || s.state == "blocked") {
		pairs = append(pairs, fmt.Sprintf("progress=%d", s.progress))
	}
	if line != "" {
		pairs = append(pairs, "msg="+base64.StdEncoding.EncodeToString([]byte(line)))
	}
	return "\x1b]7501;" + strings.Join(pairs, ":") + "\x1b\\"
}
