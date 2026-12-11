package rex

import (
	"bufio"
	"cmp"
	"context"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/igannytskyi/iflow/internal/service"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// Lines is each line read from in, trimmed, until it ends or ctx does.
func Lines(ctx context.Context, in io.Reader) <-chan string {
	typed := make(chan string)
	go func() {
		defer close(typed)
		sc := bufio.NewScanner(in)
		for sc.Scan() {
			select {
			case typed <- strings.TrimSpace(sc.Text()):
			case <-ctx.Done():
				return
			}
		}
	}()
	return typed
}

// chatHelp is what the chat takes, said when it begins and when asked.
const chatHelp = `words of your own go to the model, which knows the task
/accept            accept what the task asks you to
/refuse <why>      send it back, with why
/fix <what>        carry the task again from its plan, mending what you say
/respec <what>     carry it again from its specification, changed as you say
/resume            carry a stopped task on from where it stopped
/stop              stop the run carrying it
/close <why>       close it unfinished, with why
/help              this`

// chatIntro is what the chat says when it begins.
const chatIntro = "Write to me about this intent. When something needs you, I say what and offer ways on: type the way's number. /help lists the rest."

// Chat is the pane the person works on a task from: the conversation with
// the model about the task, the questions the task asks and how its runs
// end, and what the person types — words to the model, or a command to the
// task: accept or refuse what it asks, mend it from its plan or its
// specification when a model failed it, carry it on, stop it.
// The lines typed come by typed, read once for the pane's whole life, as
// the chat is begun again each time the service is.
func Chat(ctx context.Context, w Watch, dir string, out io.Writer, typed <-chan string) error {
	ref := protocol.ChatRef{Project: projectOf(dir), Dir: dir}
	if err := w.C.Talk(ctx, ref); err != nil {
		return err
	}
	t := &talking{c: w.C, dir: dir, ref: ref, out: out, mine: map[string]int{}}
	if doc, err := w.C.Change(ctx, dir); err == nil {
		fmt.Fprintf(out, "%s\n%s\n\n", paint(bold, clip(cmp.Or(doc.Change.Statement, doc.Change.Name), 400)), paint(dim, chatIntro))
	}
	for {
		if err := t.look(ctx); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-w.C.Done():
			fmt.Fprintln(out, paint(yellow, "the service ended; its runs are carried on when it starts again"))
			return nil
		case <-w.Moved:
		case l, ok := <-typed:
			if !ok {
				return nil
			}
			t.command(ctx, l)
		case <-time.After(w.Every):
		}
	}
}

// talking is a chat pane's hold on its task: the run carrying it, what of
// the conversation and the run it has written, and what the person typed
// here, which is not written again.
type talking struct {
	c   *service.Client
	dir string
	ref protocol.ChatRef
	out io.Writer
	run string
	// said is how many turns of the conversation are written; asked, the
	// count of the question last written; ended, the run whose end is.
	said, asked int
	ended       string
	waiting     bool
	mine        map[string]int
	stopTold    bool
	// stoppedWhy is why the task stopped, while it stands stopped; told,
	// what Rex was last told of how the task stands.
	stoppedWhy, told string
	// ways are the ways on offered last, chosen by their number, while
	// they stand; wording, the one chosen that waits for the person's
	// words.
	ways    []protocol.Way
	wording *protocol.Way
}

// look writes what moved, and tells Rex how the task stands where that
// changed.
func (t *talking) look(ctx context.Context) error {
	err := t.read(ctx)
	t.told = say(t.out, t.told, t.standing())
	return err
}

// standing is how the task stands, as the Program Status Protocol names
// it, for Rex to show on the tab and tell the person of: blocked where it
// waits on the person — a question, or a stop to carry on or mend — once
// for each, and nothing otherwise, as nothing else needs them. Only the
// chat tells it, so that each is told once.
func (t *talking) standing() standingAs {
	name := filepath.Base(t.dir)
	if s, ok := t.c.Run(t.run); t.run != "" && ok && !s.Finished {
		if s.Question != "" {
			return standingAs{"blocked", "question", name + ": " + waitingSaid, -1}
		}
		return standingAs{"clear", "", "", -1}
	}
	if t.stoppedWhy != "" {
		return standingAs{"blocked", "question", name + ": " + stoppedSaid, -1}
	}
	return standingAs{"clear", "", "", -1}
}

// What Rex is told of an intent needing the person is short: Rex shows it
// in place of the tab's name, and what is asked, or why it stopped, is read
// in the chat.
const (
	waitingSaid = "waiting for an answer"
	stoppedSaid = "stopped"
)

// read writes what moved: the run carrying the task, found where one began
// elsewhere; the conversation's new turns; the question the run asks; how
// it ended; and, once, why a stopped task stopped.
func (t *talking) read(ctx context.Context) error {
	if run, err := carrying(ctx, t.c, t.dir); err != nil {
		return err
	} else if run != "" && run != t.run {
		if err := t.c.Watch(ctx, run); err != nil {
			return err
		}
		t.run, t.asked, t.stopTold, t.stoppedWhy, t.ways, t.wording = run, 0, false, "", nil, nil
	}
	if s, ok := t.c.Chat(t.ref); ok {
		for _, m := range s.Messages[min(t.said, len(s.Messages)):] {
			switch {
			case m.Role == "person" && t.mine[m.Text] > 0:
				t.mine[m.Text]--
			case m.Role == "person":
				fmt.Fprintf(t.out, "%s %s\n", paint(cyan+bold, "you ›"), m.Text)
			default:
				fmt.Fprintf(t.out, "%s %s\n", paint(magenta+bold, "iFlow ›"), headed(strings.TrimSpace(m.Text)))
				if len(m.Ways) > 0 {
					t.offer(m.Ways)
				}
			}
		}
		t.said = len(s.Messages)
		if s.Waiting && !t.waiting {
			fmt.Fprintln(t.out, paint(dim, "  the model is answering…"))
		}
		t.waiting = s.Waiting
	}
	if s, ok := t.c.Run(t.run); t.run != "" && ok {
		if s.Question != "" && s.Asked != t.asked {
			// What is asked is put by the model, plainly, with ways to
			// answer; until it is, the person is told it waits.
			fmt.Fprintf(t.out, "\n%s\n", paint(magenta, "It waits for your answer."))
			t.asked = s.Asked
		}
		if s.Finished && t.ended != t.run {
			fmt.Fprintf(t.out, "\n%s\n", outcome(s.Outcome))
			t.ended = t.run
		}
		if !s.Finished {
			return nil
		}
	}
	if t.stopTold {
		return nil
	}
	doc, err := t.c.Change(ctx, t.dir)
	if err != nil || doc.Change.State != protocol.Stopped {
		return nil
	}
	for _, x := range slices.Backward(doc.Record) {
		if x.Stage == "stopped" {
			// What happened, and the ways on, are the model's to find
			// out and say; the record's words are read in Progress.
			t.stoppedWhy = x.Note
			if len(t.ways) == 0 {
				fmt.Fprintf(t.out, "\n%s\n", paint(magenta, "It stopped. I am looking into what happened…"))
			}
			break
		}
	}
	t.stopTold = true
	return nil
}

// command does what the person typed: a command to the task, or words to
// the model.
func (t *talking) command(ctx context.Context, line string) {
	if line == "" {
		return
	}
	if t.wording != nil {
		w := *t.wording
		t.wording, w.Words = nil, line
		t.take(ctx, w)
		return
	}
	if n, err := strconv.Atoi(line); err == nil && n >= 1 && n <= len(t.ways) {
		t.take(ctx, t.ways[n-1])
		return
	}
	verb, rest, _ := strings.Cut(line, " ")
	rest = strings.TrimSpace(rest)
	question := ""
	if t.run != "" {
		if s, ok := t.c.Run(t.run); ok && !s.Finished {
			question = s.Question
		}
	}
	var err error
	switch verb {
	case "/help":
		fmt.Fprintln(t.out, paint(dim, chatHelp))
	case "/accept":
		if question == "" {
			fmt.Fprintln(t.out, paint(yellow, "nothing is asked now"))
			return
		}
		err = t.c.Accept(ctx, t.run)
	case "/refuse":
		if question == "" || rest == "" {
			fmt.Fprintln(t.out, paint(yellow, "/refuse needs a question asked, and why"))
			return
		}
		err = t.c.Refuse(ctx, t.run, rest, nil)
	case "/fix", "/respec":
		if rest == "" {
			fmt.Fprintf(t.out, paint(yellow, "%s needs what to change\n"), verb)
			return
		}
		from := 2
		if verb == "/respec" {
			from = 1
		}
		err = t.begun(t.c.Reopen(ctx, protocol.ReopenParams{Dir: t.dir, From: from, Notes: rest}))
	case "/resume":
		err = t.begun(t.c.Resume(ctx, protocol.ResumeParams{Dir: t.dir}))
	case "/stop":
		err = t.c.Halt(ctx, t.dir)
	case "/close":
		if rest == "" {
			fmt.Fprintln(t.out, paint(yellow, "/close needs why"))
			return
		}
		err = t.c.CloseChange(ctx, t.dir, rest)
	default:
		if strings.HasPrefix(verb, "/") {
			fmt.Fprintf(t.out, paint(yellow, "%s is no command; /help says them\n"), verb)
			return
		}
		t.mine[line]++
		err = t.c.Ask(ctx, t.ref, line)
	}
	if err != nil {
		fmt.Fprintf(t.out, "%s %v\n", paint(red, "not done:"), err)
	}
}

// headings are the names the model begins the parts of what it says
// unasked with, drawn bold.
var headings = []string{"Problem:", "Cause:", "My advice:", "Question:", "What I found:"}

// headed is text with each part's name bold where a line begins with it.
func headed(text string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		for _, h := range headings {
			if rest, ok := strings.CutPrefix(l, h); ok {
				lines[i] = paint(bold, h) + rest
			}
		}
	}
	return strings.Join(lines, "\n")
}

// offer writes the ways on, numbered, and holds them to be chosen.
func (t *talking) offer(ways []protocol.Way) {
	for i, w := range ways {
		cost := ""
		if w.Cost != "" {
			cost = " " + paint(yellow, "· "+w.Cost)
		}
		fmt.Fprintf(t.out, "  %s %s%s\n", paint(blue+bold, strconv.Itoa(i+1)), w.Label, cost)
	}
	fmt.Fprintln(t.out, paint(dim, "  type a number, or write to me"))
	t.ways, t.wording = ways, nil
}

// take does the way chosen: asks first for the words it takes, where the
// person is to say them.
func (t *talking) take(ctx context.Context, w protocol.Way) {
	wordy := w.Act == "fix" || w.Act == "respec" || w.Act == "refuse" || w.Act == "close"
	if wordy && w.Words == "" {
		ask := "In a line, what is to change?"
		if w.Act == "refuse" || w.Act == "close" {
			ask = "In a line, why?"
		}
		fmt.Fprintln(t.out, paint(magenta, ask))
		t.wording = &w
		return
	}
	fmt.Fprintln(t.out, paint(dim, "  — "+w.Label))
	t.ways = nil
	t.command(ctx, strings.TrimSpace("/"+w.Act+" "+w.Words))
}

// begun takes the run a command began as the task's, and says so.
func (t *talking) begun(_ string, err error) error {
	if err != nil {
		return err
	}
	t.ended = ""
	fmt.Fprintln(t.out, paint(green, "carried on"))
	return nil
}

// outcome is how a run ended, in its colour.
func outcome(o protocol.Outcome) string {
	switch o {
	case protocol.EndLanded, protocol.EndHolds:
		return paint(green+bold, "— "+string(o))
	case protocol.EndStopped:
		return paint(yellow+bold, "— stopped")
	}
	return paint(red+bold, "— it could not go on")
}
