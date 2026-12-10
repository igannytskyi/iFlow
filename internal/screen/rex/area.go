package rex

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/igannytskyi/iflow/internal/method"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/method/meta"
	"github.com/igannytskyi/iflow/internal/service"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// target is what a row of a pane opens when it is clicked: a document of
// the change, floated over the tab; the pane of a unit's agent, focused; an
// address, opened where the person is; or an act on the task — taken at
// once, or, where it takes words, asked for them in a pane floated for it.
type target struct {
	doc, pane, url, act string
	costs               bool // what the task spent, floated over the tab
}

// row is one line of a pane, and what a click on it opens.
type row struct {
	text string
	to   target
}

// unitsDir is where a change keeps each unit's ticket, by its id.
const unitsDir = "units"

// Acts that take the person's words, asked for in a floating pane.
var worded = []string{"refuse", "fix", "respec"}

// areaView is how one area of a task stands, to be drawn: as the run
// carrying the task tells it, where one does, or as the change's folder
// says.
type areaView struct {
	n       int
	status  protocol.Status
	steps   []protocol.Step
	asks    string // the question the task waits on, in this area
	stopped string // why the task stopped, in this area
	running bool   // a run carries the task
	change  *artifact.Change
	costs   []protocol.Cost // what the task spent, in every area
}

// areaOf is area n of the task in dir, as st, the run carrying it, tells
// it, where live; as doc, its folder, says, where not.
func areaOf(n int, dir string, st service.State, live bool, doc protocol.ChangeDoc) areaView {
	v := areaView{n: n, running: live && !st.Finished, costs: doc.Costs}
	v.change, _ = artifact.Load(dir)
	if live {
		v.status = st.Areas[n]
		for _, x := range st.Steps {
			if x.Area == n {
				v.steps = append(v.steps, x)
			}
		}
		if v.status == protocol.Waiting {
			v.asks = st.Question
		}
		if st.Finished && v.status == protocol.Failed {
			v.stopped = cmp.Or(st.Error, string(st.Outcome))
		}
		return v
	}
	ch := doc.Change
	switch {
	case n == ch.Stopped:
		v.status = protocol.Failed
		for _, x := range slices.Backward(doc.Record) {
			if x.Stage == "stopped" {
				v.stopped = cmp.Or(x.Note, "stopped")
				break
			}
		}
	case n <= ch.Reached:
		v.status = protocol.Done
	}
	for _, x := range doc.Record {
		if recordArea(x.Stage) == n {
			v.steps = append(v.steps, protocol.Step{Area: n, Text: strings.TrimSpace(x.Object + " " + x.Note)})
		}
	}
	return v
}

// standing is how the area stands, as the Program Status Protocol names
// it, for Rex to show on its tab.
func (v areaView) standing() standingAs {
	last := ""
	if n := len(v.steps); n > 0 {
		last = v.steps[n-1].Text
	}
	switch v.status {
	case protocol.Working:
		return standingAs{"working", "", cmp.Or(last, "working"), -1}
	case protocol.Waiting:
		return standingAs{"blocked", "question", v.asks, -1}
	case protocol.Failed:
		return standingAs{"error", "", cmp.Or(v.stopped, last), -1}
	case protocol.Done:
		return standingAs{"done", "", last, -1}
	}
	return standingAs{"clear", "", "", -1}
}

// rows is the area drawn, each row with what a click on it opens: how it
// stands, what it made, its last steps, and what the person can do there.
func (v areaView) rows(width int) []row {
	var out []row
	add := func(text string, to target) { out = append(out, row{text, to}) }
	gap := func() { add("", target{}) }
	var here, whole tally
	for _, k := range v.costs {
		whole.add(k)
		if k.Area == v.n {
			here.add(k)
		}
	}
	add(fmt.Sprintf("%s %s   %s", mark(v.status), paint(bold, TabOf(v.n, false)),
		paint(blue, fmt.Sprintf("▸ $%.3f here, $%.3f in all", here.usd, whole.usd))), target{costs: true})
	gap()
	m := artifact.Meta{}
	if v.change != nil {
		m = v.change.Meta
	}
	link := func(file, name string) {
		if _, err := os.Stat(filepath.Join(v.dirOf(), file)); err == nil {
			add(paint(blue, "▸ "+name), target{doc: file})
		}
	}
	switch v.n {
	case 1:
		link(documents[0].file, "the intent")
		link(documents[1].file, "the specification")
		if s := m.Specification; s != nil {
			gap()
			for _, c := range s.Criteria {
				add(fmt.Sprintf("  %s %s", paint(yellow, c.ID), clip(strings.TrimPrefix(c.Criterion, c.ID+" "), width-14)), target{doc: documents[1].file})
			}
		}
	case 2:
		link(documents[2].file, "the plan")
		if p := m.Plan; p != nil {
			gap()
			for _, u := range p.Units {
				to := target{doc: documents[2].file}
				if _, err := os.Stat(filepath.Join(v.dirOf(), unitsDir, u.ID+".md")); err == nil {
					to = target{doc: filepath.Join(unitsDir, u.ID+".md")}
				}
				after := ""
				if len(u.DependsOn) > 0 {
					after = paint(dim, " after "+strings.Join(u.DependsOn, ", "))
				}
				add(fmt.Sprintf("  %s %s%s", paint(yellow, u.ID), clip(cmp.Or(u.Title, strings.Join(u.Scope, " ")), width-40), after), to)
			}
		}
	case 3:
		link(documents[3].file, "the admission")
		if a := m.Admission; a != nil {
			gap()
			for _, d := range a.Decisions {
				outcome := string(d.Outcome)
				if d.Outcome == meta.Admitted {
					outcome = paint(green, outcome)
				} else {
					outcome = paint(magenta, outcome)
				}
				add(fmt.Sprintf("  %s %s %s", paint(yellow, d.Unit), outcome, paint(dim, clip(d.Condition, width-36))), target{doc: documents[3].file})
			}
		}
	case 4:
		link(documents[4].file, "the execution")
		if p := m.Plan; p != nil {
			gap()
			left := map[string]string{}
			if e := m.Execution; e != nil {
				for _, r := range e.Runs {
					left[r.Unit] = cmp.Or(r.Candidate, string(r.Terminal))
				}
			}
			for _, u := range p.Units {
				state := paint(dim, "not begun")
				switch {
				case left[u.ID] != "":
					state = paint(green, "✓ "+left[u.ID])
				case v.status == protocol.Working:
					state = paint(yellow, "● at work")
				}
				add(fmt.Sprintf("  %s %s  %s", paint(yellow, u.ID), state, paint(dim, clip(u.Title, width-40))), target{pane: u.ID})
			}
		}
	case 5:
		link(documents[5].file, "the assurance")
		if a := m.Assurance; a != nil {
			gap()
			for _, x := range a.Verdicts {
				outcome := paint(yellow, string(x.Outcome))
				switch x.Outcome {
				case meta.Met:
					outcome = paint(green, "✓ met")
				case meta.Failed:
					outcome = paint(red, "✗ failed")
				}
				add(fmt.Sprintf("  %s %s %s", paint(yellow, x.Unit), paint(yellow, x.Criterion), outcome), target{doc: documents[5].file})
			}
		}
	case 6:
		link(documents[6].file, "the landing")
		if l := m.Landing; l != nil {
			if l.Commit != "" {
				add("  commit "+paint(yellow, l.Commit), target{})
			}
			if l.PullRequest != "" {
				add(paint(blue, "▸ "+l.PullRequest), target{url: l.PullRequest})
			}
		}
		link(documents[7].file, "the record")
	}
	if len(v.steps) > 0 {
		gap()
		shown := doneShown
		if v.status != protocol.Done {
			shown = stepsShown
		}
		for _, x := range v.steps[max(0, len(v.steps)-shown):] {
			text := "  " + clip(x.Text, width-4)
			if x.Bad {
				text = paint(red, text)
			} else {
				text = paint(dim, text)
			}
			add(text, target{})
		}
	}
	button := func(act, text string) { add(paint(blue, "  ▸ "+text), target{act: act}) }
	switch {
	case v.asks != "":
		gap()
		add(paint(magenta+bold, "waits for you"), target{})
		for _, line := range strings.Split(v.asks, "\n") {
			add("  "+clip(line, width-4), target{})
		}
		button("accept", "accept")
		button("refuse", "send it back, saying why")
	case v.stopped != "":
		gap()
		add(paint(red+bold, "stopped here"), target{})
		add("  "+clip(v.stopped, width-4), target{})
		button("resume", "carry it on from here")
		button("fix", "mend it, carried again from its plan")
		button("respec", "change its specification, carried again from there")
	case v.running && v.status == protocol.Working:
		gap()
		button("stop", "stop it")
	}
	return out
}

// dirOf is the change's folder, as it was read.
func (v areaView) dirOf() string {
	if v.change == nil {
		return ""
	}
	return v.change.Dir
}

// Area is the pane of area n of the task in dir: what the area made and
// how it stands, redrawn as the run carrying the task moves; each row
// opens with a click what it names — a document floated over the tab, a
// unit's agent focused, the pull request in the browser, an act on the
// task. The tab is labelled done once the area is passed, and Rex told
// how the area stands, so that the tab shows it.
func Area(ctx context.Context, w Watch, h Here, dir string, n int, t Term) error {
	clicks, err := t.listen(ctx)
	if err != nil {
		return err
	}
	defer t.close()
	s := &screen{out: t.Out}
	told, labelled, watched, top := "", "", "", 0
	var shown []row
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
		st, live := w.C.Run(run)
		live = live && run != ""
		doc, err := w.C.Change(ctx, dir)
		if err != nil {
			return err
		}
		v := areaOf(n, dir, st, live, doc)
		if label := TabOf(n, v.status == protocol.Done); label != labelled && h.Session != "" {
			if h.Label(ctx, label) == nil {
				labelled = label
			}
		}
		width, height := t.size()
		shown = v.rows(width)
		top = min(top, max(0, len(shown)-height))
		draw := func() {
			var b strings.Builder
			for i, r := range shown[top:min(len(shown), top+height)] {
				if i > 0 {
					b.WriteString("\r\n")
				}
				b.WriteString(r.text)
			}
			s.show(b.String())
			told = say(t.Out, told, v.standing())
		}
		draw()
		for waiting := true; waiting; {
			select {
			case <-ctx.Done():
				return nil
			case <-w.C.Done():
				return nil
			case <-w.Moved:
				waiting = false
			case <-time.After(w.Every):
				waiting = false
			case c, ok := <-clicks:
				if !ok {
					return nil
				}
				switch {
				case c.wheel != 0:
					top = max(0, min(top+c.wheel, len(shown)-height))
					draw()
				case c.row >= 0 && top+c.row < len(shown):
					open(ctx, w, h, dir, shown[top+c.row].to, t.Out)
					waiting = false
				}
			}
		}
	}
}

// open opens what a clicked row names, saying in the pane what failed.
func open(ctx context.Context, w Watch, h Here, dir string, to target, out io.Writer) {
	var err error
	switch {
	case to.doc != "":
		err = h.Float(ctx, paneOf(h.Iflow, filepath.Base(to.doc), PaneDoc, dir, to.doc))
	case to.pane != "":
		err = h.Focus(ctx, to.pane)
	case to.costs:
		err = h.Float(ctx, paneOf(h.Iflow, "costs", PaneCosts, dir))
	case to.url != "":
		err = h.Browse(ctx, to.url)
	case slices.Contains(worded, to.act):
		err = h.Float(ctx, paneOf(h.Iflow, to.act, PaneAsk, dir, to.act))
	case to.act != "":
		err = Act(ctx, w.C, dir, to.act, "", io.Discard)
	}
	if err != nil {
		fmt.Fprintf(out, "\r\n%s", paint(red, clip(err.Error(), 200)))
	}
}

// stepsShown is how many of an area's last steps its pane shows: of the
// area at work, and of each area done.
const stepsShown, doneShown = 8, 1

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
