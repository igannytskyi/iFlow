package rex

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/igannytskyi/iflow/internal/console"
	"github.com/igannytskyi/iflow/internal/method/artifact"
)

// Progress is the pane of how an intent's agents and checks go: the whos
// that have said something, along its top, and beneath them what the one
// chosen says, in colour, its latest at the foot. Until a who is clicked,
// the one that said something last is shown; clicked again, the pane
// follows the latest once more. The wheel scrolls back, G to the foot;
// [ and ] go from one who to the next. Each console file is read every
// read. It tells Rex nothing: what needs the person, the chat tells.
func Progress(ctx context.Context, dir string, read time.Duration, t *Term) error {
	clicks, err := t.listen(ctx)
	if err != nil {
		return err
	}
	defer t.close()
	p := &progress{dir: dir, box: filepath.Join(dir, artifact.ConsoleDir), heard: map[string]*heard{}}
	s := &screen{out: t.Out}
	tick := time.NewTicker(read)
	defer tick.Stop()
	for {
		p.look()
		width, height := t.size()
		s.show(p.draw(width, height))
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		case c, ok := <-clicks:
			if !ok {
				return nil
			}
			p.do(c)
		}
	}
}

// heard is what one who said, read so far: its lines, and what is left of
// one not yet ended.
type heard struct {
	at    int64
	part  []byte
	lines []string
}

// progress is the pane's hold on an intent's consoles.
type progress struct {
	dir string
	box string
	// stop is the crossing of the record the intent stopped on, shown
	// as the who whyStopped; 0 while it does not stand stopped.
	stop  int
	whos  []string
	heard map[string]*heard
	// latest is the who that said something last; chosen, the one the
	// person clicked, "" while the pane follows the latest; back, how many
	// rows the person scrolled back from the foot.
	latest, chosen string
	back           int
	// spans is where each who's name is on the top row, by its first and
	// past its last column.
	spans [][3]int
}

// look reads what each who said since it was last read.
func (p *progress) look() {
	p.whos = console.Whos(p.box)
	for _, who := range p.whos {
		h := p.heard[who]
		if h == nil {
			h = &heard{}
			p.heard[who] = h
		}
		b, err := os.ReadFile(filepath.Join(p.box, console.Name(who)))
		if err != nil || int64(len(b)) <= h.at {
			continue
		}
		chunk := append(h.part, b[h.at:]...)
		h.at = int64(len(b))
		lines := bytes.Split(chunk, []byte("\n"))
		h.part = append([]byte(nil), lines[len(lines)-1]...)
		for _, l := range lines[:len(lines)-1] {
			if text, kept := said(string(l)); kept {
				h.lines = append(h.lines, text)
			}
		}
		p.latest = who
	}
	p.lookStop()
}

// whyStopped is the who that says why the intent stopped, as its record
// has it: the detail the chat puts in plain words.
const whyStopped = "why it stopped"

// lookStop shows why the intent stopped, first among the whos, and the
// one shown when it newly stopped, while it stands stopped.
func (p *progress) lookStop() {
	rec, err := artifact.ReadRecord(p.dir)
	if err != nil || len(rec) == 0 || rec[len(rec)-1].Stage != "stopped" {
		p.stop = 0
		return
	}
	last := rec[len(rec)-1]
	p.whos = append([]string{whyStopped}, p.whos...)
	p.heard[whyStopped] = &heard{lines: strings.Split(strings.TrimSpace(last.Note), "\n")}
	if p.stop != last.N {
		p.stop, p.latest = last.N, whyStopped
	}
}

// shown is the who the pane shows.
func (p *progress) shown() string {
	if p.chosen != "" {
		return p.chosen
	}
	return p.latest
}

// whoWidth bounds a who's name on the top row.
const whoWidth = 24

// draw is the pane, width by height cells.
func (p *progress) draw(width, height int) string {
	if len(p.whos) == 0 {
		return paint(dim, "nothing has run yet: what the intent's agents and checks do shows here as they do it")
	}
	var top strings.Builder
	p.spans = p.spans[:0]
	col := 0
	for i, who := range p.whos {
		name := " " + clip(who, whoWidth) + " "
		n := len([]rune(name))
		if col+n > width {
			break
		}
		p.spans = append(p.spans, [3]int{col, col + n, i})
		switch {
		case who == p.shown() && p.chosen != "":
			top.WriteString(paint(picked+bold, name))
		case who == p.shown():
			top.WriteString(paint(picked, name))
		default:
			top.WriteString(paint(dim, name))
		}
		col += n
	}
	lines := p.heard[p.shown()].lines
	if p.shown() == whyStopped {
		lines = wrapped(lines, width) // read whole: it is the detail itself
	}
	rows := max(1, height-1)
	p.back = max(0, min(p.back, len(lines)-rows))
	end := len(lines) - p.back
	var b strings.Builder
	b.WriteString(top.String())
	if p.back > 0 {
		b.WriteString(paint(dim, " ↑ G"))
	}
	for _, l := range lines[max(0, end-rows):end] {
		b.WriteString("\r\n" + coloured(clipKept(l, width)))
	}
	return b.String()
}

// wrapped is lines broken to width runes each.
func wrapped(lines []string, width int) []string {
	var out []string
	for _, l := range lines {
		r := []rune(l)
		for width > 0 && len(r) > width {
			out = append(out, string(r[:width]))
			r = r[width:]
		}
		out = append(out, string(r))
	}
	return out
}

// clipKept is l cut to n runes, its spacing kept.
func clipKept(l string, n int) string {
	if r := []rune(l); len(r) > n {
		return string(r[:max(0, n-1)]) + "…"
	}
	return l
}

// do does what the person did: a who clicked on the top row, the wheel
// turned, a key.
func (p *progress) do(c click) {
	switch {
	case c.wheel != 0:
		p.back = max(0, p.back-c.wheel)
	case c.row == 0:
		for _, s := range p.spans {
			if c.col >= s[0] && c.col < s[1] {
				who := p.whos[s[2]]
				if p.chosen == who {
					who = ""
				}
				p.chosen, p.back = who, 0
			}
		}
	case c.key == 'G':
		p.back = 0
	case c.key == '[' || c.key == ']':
		i := slices.Index(p.whos, p.shown())
		step := 1
		if c.key == '[' {
			step = -1
		}
		if len(p.whos) > 0 {
			p.chosen, p.back = p.whos[(max(i, 0)+step+len(p.whos))%len(p.whos)], 0
		}
	}
}
