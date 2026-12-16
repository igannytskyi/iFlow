package rex

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/igannytskyi/iflow/internal/service/protocol"
	"github.com/igannytskyi/iflow/internal/worktree"
)

// target is what a row of the intents' list opens: an intent's tab; a
// document floated over this tab, of the intent in dir, or of this tab's
// where dir is ""; the chat where this one waits on the person; a new
// intent asked for; or a project's completed intents, shown or put away.
type target struct {
	dir, doc   string
	chat, made bool
	completed  string // the project's name
}

// row is one line of a pane, and what a click on it, or Enter on it,
// opens; a row that opens nothing is passed over by the cursor.
type row struct {
	text string
	to   target
}

// opens says whether the row opens something.
func (r row) opens() bool { return r.to != target{} }

// sized is how many lines an intent's worktree adds and removes, where it
// has one.
type sized func(dir string) (added, removed int, ok bool)

// standing is how an intent stands in the list: waiting on the person,
// carried by a run, stopped, or none of these.
type standing int

const (
	resting standing = iota
	working
	waiting
	stopped
)

// markOf is how an intent standing so is drawn.
func markOf(s standing) string {
	switch s {
	case waiting:
		return paint(magenta+bold, "●")
	case working:
		return paint(yellow, "◐")
	case stopped:
		return paint(red, "✗")
	}
	return paint(dim, "○")
}

// standingOf is how the intent in dir stands, by the runs of the service
// and its folder.
func standingOf(c protocol.Change, runs []protocol.RunSummary) (standing, string) {
	for _, r := range slices.Backward(runs) {
		if r.Dir != c.Dir || r.Finished {
			continue
		}
		if r.Question != "" {
			return waiting, r.Question
		}
		return working, ""
	}
	if c.State == protocol.Stopped {
		return stopped, ""
	}
	return resting, ""
}

// intentRows is the list drawn, width cells wide less the margin each
// row is drawn after, no row wrapping: a row to ask for a new
// intent, then each project's intents still open under its name, here's
// marked; beneath it, what it waits on, how much its worktree changes,
// and its documents, each opened with a click. Those that landed or were
// closed are one row at the project's foot, listed beneath it where shown
// holds the project: they have no tab, and each opens the last it wrote.
func intentRows(projects []protocol.Project, runs []protocol.RunSummary, here string, size sized, shown map[string]bool, width int) []row {
	width-- // the margin
	out := []row{{paint(blue, clip("+ New intent", max(1, width))), target{made: true}}}
	for _, p := range projects {
		var open, completed []protocol.Change
		for _, c := range p.Changes {
			if c.State == protocol.Carried || c.State == protocol.Stopped {
				open = append(open, c)
			}
			if c.State == protocol.Landed || c.State == protocol.Closed {
				completed = append(completed, c)
			}
		}
		if len(open)+len(completed) == 0 {
			continue
		}
		out = append(out, row{}, row{text: paint(dim, clip("── "+p.Name+" ──", width))})
		for _, c := range open {
			st, asks := standingOf(c, runs)
			name := clip(filepath.Base(c.Dir), max(1, width-2)) // after the mark and a space
			if c.Dir != here {
				out = append(out, row{markOf(st) + " " + name, target{dir: c.Dir}})
				continue
			}
			out = append(out, row{markOf(st) + " " + paint(bold, name), target{dir: c.Dir}})
			if st == waiting {
				out = append(out, row{"  " + paint(magenta, clip(asks, max(1, width-2))), target{chat: true}})
			}
			if added, removed, ok := size(c.Dir); ok {
				plus, minus := fmt.Sprintf("+%d", added), fmt.Sprintf("−%d", removed)
				if len([]rune(plus+" "+minus)) <= width-2 {
					out = append(out, row{text: "  " + paint(green, plus) + " " + paint(red, minus)})
				}
			}
			for _, d := range documents {
				if _, err := os.Stat(filepath.Join(c.Dir, d.file)); err == nil {
					out = append(out, row{"  " + paint(blue, clip(d.name, max(1, width-2))), target{doc: d.file}})
				}
			}
		}
		if len(completed) == 0 {
			continue
		}
		fold := "▸"
		if shown[p.Name] {
			fold = "▾"
		}
		out = append(out, row{paint(dim, clip(fmt.Sprintf("%s Completed (%d)", fold, len(completed)), width)), target{completed: p.Name}})
		if !shown[p.Name] {
			continue
		}
		for _, c := range completed {
			mark, doc := paint(green, "✓"), "06-landing.md"
			if c.State == protocol.Closed {
				mark, doc = paint(dim, "–"), "record.md" // why it was closed is in its record
			}
			out = append(out, row{"  " + mark + " " + clip(filepath.Base(c.Dir), max(1, width-4)), target{dir: c.Dir, doc: doc}})
		}
	}
	return out
}

// worktreeSize is how much the worktree of the intent in dir changes,
// where it has one: the folder the service keeps it in, as this machine's
// user keeps it.
func worktreeSize(ctx context.Context) sized {
	root, err := worktree.Root()
	return func(dir string) (int, int, bool) {
		if err != nil {
			return 0, 0, false
		}
		t := worktree.Of(root, projectOf(dir), filepath.Base(dir))
		if !t.Exists() {
			return 0, 0, false
		}
		a, r, err := t.Size(ctx)
		return a, r, err == nil
	}
}

// Intents is the pane of the intents of every project, this tab's — the
// intent in dir — marked, and beneath it its documents. A click on an
// intent shows its tab; on a document, floats it over this one; on a
// project's completed intents, lists them or puts them away; on what
// this one waits for, focuses the chat; on "+ New intent", asks for one.
// j and k, or the arrows, move the cursor; Enter opens what it is on; n
// asks for a new intent. The wheel scrolls.
func Intents(ctx context.Context, w Watch, h Here, dir string, t *Term) error {
	clicks, err := t.listen(ctx)
	if err != nil {
		return err
	}
	defer t.close()
	s := &screen{out: t.Out}
	size := worktreeSize(ctx)
	top, cursor, shown := 0, -1, map[string]bool{}
	open := func(projects []protocol.Project, to target) {
		if to.completed != "" {
			shown[to.completed] = !shown[to.completed]
			return
		}
		openRow(ctx, h, dir, projects, to, t)
	}
	for {
		projects, err := w.C.Projects(ctx)
		if err != nil {
			return err
		}
		runs, err := w.C.Runs(ctx)
		if err != nil {
			return err
		}
		width, height := t.size()
		rows := intentRows(projects, runs, dir, size, shown, width)
		if cursor < 0 || cursor >= len(rows) || !rows[cursor].opens() {
			cursor = slices.IndexFunc(rows, func(r row) bool { return r.to.dir == dir })
		}
		draw := func() {
			top = max(0, min(top, len(rows)-height))
			var b strings.Builder
			for i, r := range rows[top:min(len(rows), top+height)] {
				if i > 0 {
					b.WriteString("\r\n")
				}
				if top+i == cursor {
					b.WriteString(highlit(" "+r.text, width))
				} else {
					b.WriteString(" " + r.text)
				}
			}
			s.show(b.String())
		}
		draw()
		for looking := true; looking; {
			select {
			case <-ctx.Done():
				return nil
			case <-w.C.Done():
				return nil
			case <-w.Moved:
				looking = false
			case <-time.After(w.Every):
				looking = false
			case c, ok := <-clicks:
				if !ok {
					return nil
				}
				switch {
				case c.wheel != 0:
					top = max(0, min(top+c.wheel, len(rows)-height))
					draw()
				case c.row >= 0 && top+c.row < len(rows) && rows[top+c.row].opens():
					cursor = top + c.row
					draw()
					open(projects, rows[cursor].to)
					looking = false
				case c.key == keyDown || c.key == keyUp:
					cursor = step(rows, cursor, c.key == keyDown)
					draw()
				case c.key == keyEnter && cursor >= 0:
					open(projects, rows[cursor].to)
					looking = false
				case c.key == 'n':
					openRow(ctx, h, dir, projects, target{made: true}, t)
				}
			}
		}
	}
}

// step is the next row from cursor, down or up, that opens something.
func step(rows []row, cursor int, down bool) int {
	d := -1
	if down {
		d = 1
	}
	for i := cursor + d; i >= 0 && i < len(rows); i += d {
		if rows[i].opens() {
			return i
		}
	}
	return cursor
}

// openRow opens what a row names, saying in the pane what failed.
func openRow(ctx context.Context, h Here, dir string, projects []protocol.Project, to target, t *Term) {
	var err error
	switch {
	case to.made:
		err = h.Float(ctx, paneOf(h.Iflow, "New intent", PaneNew))
	case to.doc != "":
		err = h.Float(ctx, reader(h.Iflow, cmp.Or(to.dir, dir), to.doc))
	case to.chat:
		err = h.Focus(ctx, labelChat)
	case to.dir == dir:
		err = h.Focus(ctx, labelChat)
	case to.dir != "":
		shown, _ := Open(projects, "")
		err = h.Show(ctx, TabsOf(shown)[to.dir])
	}
	if err != nil {
		fmt.Fprintf(t.Out, "\r\n%s", paint(red, clip(err.Error(), 200)))
	}
}

// glowWidth is wider than any pane: glow wraps at the lesser of it and
// the pane's width, so a document fills the pane it floats in, not the
// 80 columns glow keeps by default.
const glowWidth = "10000"

// reader is the pane a document is read in, floated over the tab: glow,
// which draws Markdown as it is meant and reads the file again as it is
// written, where it is there; iflow's own drawing of it where not.
func reader(iflow Program, dir, file string) layout {
	glow, err := exec.LookPath("glow")
	if err != nil {
		return paneOf(iflow, file, PaneDoc, dir, file)
	}
	return iflow.run(file, glow, "--tui", "--width", glowWidth, filepath.Join(dir, file))
}
