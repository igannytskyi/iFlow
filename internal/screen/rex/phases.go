package rex

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/igannytskyi/iflow/internal/method"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/service"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// stepsShown is how many of an area's last steps its pane shows: of the
// area at work, and of each area done.
const stepsShown, doneShown = 8, 1

// Phases is the pane of a task's path: its six areas, each as it stands —
// done, at work, waiting on the person, stopped, not reached — with the
// last of its steps, redrawn as the run carrying it moves; a change no run
// carries, as its folder and its record say.
func Phases(ctx context.Context, w Watch, dir string, out io.Writer) error {
	s := &screen{out: out}
	watched := ""
	for {
		run, err := carrying(ctx, w.C, dir)
		if err != nil {
			return err
		}
		if run != "" && run != watched {
			if err := w.C.Watch(ctx, run); err != nil {
				return err
			}
			watched = run
		}
		if st, ok := w.C.Run(run); run != "" && ok {
			s.show(livePhases(st))
		} else if doc, err := w.C.Change(ctx, dir); err == nil {
			s.show(stillPhases(doc))
		}
		if !w.next(ctx) {
			return nil
		}
	}
}

// mark is how an area standing so is drawn.
func mark(s protocol.Status) string {
	switch s {
	case protocol.Done:
		return paint(green, "✓")
	case protocol.Working:
		return paint(yellow, "●")
	case protocol.Waiting:
		return paint(magenta, "?")
	case protocol.Failed:
		return paint(red, "✗")
	}
	return paint(dim, "·")
}

// livePhases is a run's path as it is told.
func livePhases(st service.State) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n\n", paint(bold, clip(st.Statement, 200)))
	for n := 1; n <= 6; n++ {
		a := st.Areas[n]
		name := areaNames[n]
		if a == protocol.Working || a == protocol.Waiting {
			name = paint(bold, name)
		}
		fmt.Fprintf(&b, " %s %d %s\n", mark(a), n, name)
		var steps []protocol.Step
		for _, x := range st.Steps {
			if x.Area == n {
				steps = append(steps, x)
			}
		}
		shown := doneShown
		if a == protocol.Working || a == protocol.Waiting || a == protocol.Failed {
			shown = stepsShown
		}
		if a == protocol.Idle {
			shown = 0
		}
		for _, x := range steps[max(0, len(steps)-shown):] {
			text := "    " + clip(x.Text, 110)
			switch {
			case x.Bad:
				text = paint(red, "  ! "+clip(x.Text, 110))
			case a == protocol.Done:
				text = paint(dim, text)
			}
			fmt.Fprintln(&b, text)
		}
	}
	if st.Question != "" {
		fmt.Fprintf(&b, "\n%s\n  %s\n  %s\n", paint(magenta+bold, "waits for you"), clip(st.Question, 400),
			paint(dim, "answer in the chat: /accept, or /refuse and why"))
	}
	if st.Finished {
		fmt.Fprintf(&b, "\n%s\n", outcome(st.Outcome, st.Error))
	}
	return b.String()
}

// outcome is how a run ended, in its colour.
func outcome(o protocol.Outcome, why string) string {
	switch o {
	case protocol.EndLanded, protocol.EndHolds:
		return paint(green+bold, "— "+string(o))
	case protocol.EndStopped:
		return paint(yellow+bold, "— stopped: /resume carries it on, /fix what to mend")
	}
	return paint(red+bold, "— "+cmp.Or(why, string(o)))
}

// stillPhases is the path of a change no run carries: each area by how
// far the change came and where it stopped, with the last of its record
// in that area, and why it stopped.
func stillPhases(doc protocol.ChangeDoc) string {
	ch := doc.Change
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n  %s\n\n", paint(bold, clip(cmp.Or(ch.Statement, ch.Name), 200)), ch.State)
	why := ""
	for _, x := range slices.Backward(doc.Record) {
		if x.Stage == "stopped" {
			why = x.Note
			break
		}
	}
	for n := 1; n <= 6; n++ {
		s := protocol.Idle
		switch {
		case n == ch.Stopped:
			s = protocol.Failed
		case n <= ch.Reached:
			s = protocol.Done
		}
		fmt.Fprintf(&b, " %s %d %s\n", mark(s), n, areaNames[n])
		var in []protocol.Crossing
		for _, x := range doc.Record {
			if recordArea(x.Stage) == n {
				in = append(in, x)
			}
		}
		shown := doneShown
		if s == protocol.Failed {
			shown = stepsShown
		}
		for _, x := range in[max(0, len(in)-shown):] {
			fmt.Fprintln(&b, paint(dim, fmt.Sprintf("    %s %s", x.Object, clip(x.Note, 100))))
		}
	}
	if why != "" && ch.State == protocol.Stopped {
		fmt.Fprintf(&b, "\n%s\n%s\n", paint(red+bold, "why it stopped"), why)
		fmt.Fprintln(&b, paint(dim, "\nin the chat: /resume carries it on; /fix what to mend carries it again from its plan"))
	}
	return b.String()
}

// recordArea is the area a crossing of the record is in, by the stage the
// record names it with; 0 where it names none, as a review or a stop.
func recordArea(stage string) int {
	for _, s := range artifact.Stages {
		if s.Name() == stage {
			return method.StageArea[s]
		}
	}
	return 0
}
