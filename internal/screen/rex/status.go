package rex

import (
	"bufio"
	"cmp"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/igannytskyi/iflow/internal/service"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// statusPane is the label of a task's own pane: the path of the task, step
// by step, and how it stands.
const statusPane = "task"

// Status is a task's own pane: the steps of the run carrying the change in
// dir, as they are taken, and how it stands said to the terminal by the
// Program Status Protocol — working, blocked on the person's answer, done
// or failed — which Rex shows on the tab, the pane and the session, on
// every device. A question is answered in the pane: accept, or the notes
// to send it back with. It goes on until ctx ends, showing how the change
// ended once it has; moved is told each move of a run the client watches.
func Status(ctx context.Context, c *service.Client, moved <-chan string, dir string, out io.Writer, in io.Reader) error {
	answers := make(chan string)
	go func() {
		sc := bufio.NewScanner(in)
		for sc.Scan() {
			select {
			case answers <- strings.TrimSpace(sc.Text()):
			case <-ctx.Done():
				return
			}
		}
	}()
	run, err := carrying(ctx, c, dir)
	if err != nil {
		return err
	}
	if run == "" {
		state := ended(ctx, c, dir)
		fmt.Fprintf(out, "  no run carries it now: it %s\n", cmp.Or(string(state), "was never carried"))
		say(out, "", standing(protocol.Change{State: state}, service.State{}, false))
		<-ctx.Done()
		return nil
	}
	if err := c.Watch(ctx, run); err != nil {
		return err
	}
	var told string
	shown, asked := 0, 0
	for {
		s, ok := c.Run(run)
		if ok {
			for _, st := range s.Steps[min(shown, len(s.Steps)):] {
				mark := " "
				if st.Bad {
					mark = "!"
				}
				fmt.Fprintf(out, "%s %d  %s\n", mark, st.Area, st.Text)
			}
			shown = len(s.Steps)
			// A question is told from the one before by its count, not its
			// words: assurance, carried again, asks the same words anew.
			if s.Question != "" && s.Asked != asked {
				asked = s.Asked
				fmt.Fprintf(out, "\n? %s\n? type accept, or the notes to send it back with, and press return\n", s.Question)
			}
			if s.Finished && s.Outcome != "" {
				fmt.Fprintf(out, "\n— %s %s\n", s.Outcome, s.Error)
			}
			told = say(out, told, standing(protocol.Change{}, s, true))
		}
		select {
		case <-ctx.Done():
			return nil
		case <-c.Done():
			fmt.Fprintln(out, "  the service ended; the runs it kept are carried on when it starts again")
			say(out, told, standingAs{state: "idle", msg: "the service ended"})
			<-ctx.Done()
			return nil
		case <-moved:
		case a := <-answers:
			s, _ := c.Run(run)
			switch {
			case s.Question == "" || a == "":
				fmt.Fprintln(out, "  nothing is asked now")
			case a == "accept":
				err = c.Accept(ctx, run)
			default:
				err = c.Refuse(ctx, run, a, nil)
			}
			if err != nil {
				fmt.Fprintf(out, "  the answer was not taken: %v\n", err)
			}
		}
	}
}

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

// ended is how the change in dir stands, by its project's list.
func ended(ctx context.Context, c *service.Client, dir string) protocol.ChangeState {
	ps, err := c.Projects(ctx, filepath.Dir(filepath.Dir(dir))) // <project>/changes/<name>
	if err != nil {
		return ""
	}
	for _, p := range ps {
		for _, ch := range p.Changes {
			if ch.Dir == dir {
				return ch.State
			}
		}
	}
	return ""
}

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

// standing is how a task stands, as the protocol names it — state, kind,
// line: a run waiting on the person is blocked on a question; one working
// says its latest step; one ended is done, idle or an error; a change no
// run carries is as its folder says.
func standing(c protocol.Change, s service.State, live bool) standingAs {
	if live {
		done := 0
		for _, a := range s.Areas[1:] {
			if a == protocol.Done {
				done++
			}
		}
		progress := done * 100 / (len(s.Areas) - 1)
		switch {
		case s.Question != "":
			return standingAs{"blocked", "question", s.Question, progress}
		case s.Finished && (s.Outcome == protocol.EndLanded || s.Outcome == protocol.EndHolds):
			return standingAs{"done", "", string(s.Outcome), -1}
		case s.Finished && s.Outcome == protocol.EndStopped:
			return standingAs{"idle", "", "stopped", -1}
		case s.Finished:
			return standingAs{"error", "", cmp.Or(s.Error, string(s.Outcome)), -1}
		}
		msg := "working"
		if n := len(s.Steps); n > 0 {
			msg = s.Steps[n-1].Text
		}
		return standingAs{"working", "", msg, progress}
	}
	switch c.State {
	case protocol.Landed, protocol.Closed:
		return standingAs{"done", "", string(c.State), -1}
	case protocol.Stopped:
		return standingAs{"idle", "", "stopped", -1}
	}
	return standingAs{"clear", "", "", -1}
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
