package rex

import (
	"context"
	"io"
	"os"
	"strconv"
	"strings"

	"golang.org/x/term"
)

// Term is the terminal a pane is drawn in and read from.
type Term struct {
	In  *os.File
	Out io.Writer
	// was is how the terminal was before the pane took it raw.
	was *term.State
	// heard is what the person does with the mouse, read once for the
	// pane's whole life.
	heard <-chan click
}

// click is what the person did in a pane: pressed on row and col (from 0,
// the pane's top left), turned the wheel by wheel rows, or typed key; -1
// for a row where none was pressed on.
type click struct {
	row, col, wheel int
	key             rune
}

// The keys a pane is told of, the arrows read as the keys that move the
// same way.
const (
	keyUp    = 'k'
	keyDown  = 'j'
	keyEnter = '\r'
	keyEsc   = 0x1b
)

// The mouse as the terminal reports it, in SGR's encoding: a press of its
// first button, and the wheel's two turns.
const (
	pressed   = 0
	wheelUp   = 64
	wheelDown = 65
	// wheelRows is how many rows a turn of the wheel moves.
	wheelRows = 3
)

// The sequences that ask the terminal to report the mouse's presses in
// SGR's encoding, and to stop.
const (
	mouseOn  = "\x1b[?1000h\x1b[?1006h\x1b[?25l"
	mouseOff = "\x1b[?1000l\x1b[?1006l\x1b[?25h"
)

// listen takes the terminal raw, asks it for the mouse, and gives what
// the person does with it until ctx ends or the input does — or Ctrl-C is
// pressed, the pane's own end, as it is no signal while raw.
func (t *Term) listen(ctx context.Context) (<-chan click, error) {
	if err := t.raw(); err != nil {
		return nil, err
	}
	_, _ = io.WriteString(t.Out, mouseOn)
	if t.heard != nil {
		return t.heard, nil
	}
	out := make(chan click)
	t.heard = out
	go func() {
		defer close(out)
		buf := make([]byte, 256)
		var held []byte
		for {
			n, err := t.In.Read(buf)
			if err != nil {
				return
			}
			var cs []click
			var quit bool
			cs, held, quit = clicks(append(held, buf[:n]...))
			for _, c := range cs {
				select {
				case out <- c:
				case <-ctx.Done():
					return
				}
			}
			if quit {
				return
			}
		}
	}()
	return out, nil
}

// keys takes the terminal raw and gives each byte typed, until ctx ends
// or the input does; the mouse is left to the terminal, its wheel to
// scroll back.
func (t *Term) keys(ctx context.Context) (<-chan byte, error) {
	if err := t.raw(); err != nil {
		return nil, err
	}
	out := make(chan byte)
	go func() {
		defer close(out)
		buf := make([]byte, 64)
		for {
			n, err := t.In.Read(buf)
			if err != nil {
				return
			}
			for _, b := range buf[:n] {
				select {
				case out <- b:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return out, nil
}

// raw takes the terminal raw: each byte read as it is typed, nothing
// echoed.
func (t *Term) raw() error {
	was, err := term.MakeRaw(int(t.In.Fd()))
	if err != nil {
		return err
	}
	t.was = was
	return nil
}

// close gives the terminal back as it was; once, however often called.
func (t *Term) close() {
	if t.was == nil {
		return
	}
	_, _ = io.WriteString(t.Out, mouseOff)
	_ = term.Restore(int(t.In.Fd()), t.was)
	t.was = nil
}

// size is the pane's width and height, in cells; a terminal's least where
// it does not say.
func (t *Term) size() (int, int) {
	f, ok := t.Out.(*os.File)
	if !ok {
		return 80, 24
	}
	w, h, err := term.GetSize(int(f.Fd()))
	if err != nil || w <= 0 || h <= 0 {
		return 80, 24
	}
	return w, h
}

// clicks reads what the terminal sent: the mouse's presses and wheel
// turns in it, the keys typed, what is left of a report not yet whole,
// and whether Ctrl-C was pressed.
func clicks(in []byte) (out []click, rest []byte, quit bool) {
	s := string(in)
	for len(s) > 0 {
		switch {
		case s[0] == 0x03:
			return out, nil, true
		case s == "\x1b":
			return append(out, click{row: -1, key: keyEsc}), nil, false
		case strings.HasPrefix(s, "\x1b[A"), strings.HasPrefix(s, "\x1bOA"):
			out, s = append(out, click{row: -1, key: keyUp}), s[3:]
		case strings.HasPrefix(s, "\x1b[B"), strings.HasPrefix(s, "\x1bOB"):
			out, s = append(out, click{row: -1, key: keyDown}), s[3:]
		case strings.HasPrefix(s, "\x1b[<"):
			end := strings.IndexAny(s, "Mm")
			if end < 0 {
				return out, []byte(s), false
			}
			report, released := s[3:end], s[end] == 'm'
			s = s[end+1:]
			if c, ok := mouse(report); ok && !released {
				out = append(out, c)
			}
		case strings.HasPrefix("\x1b[<", s):
			return out, []byte(s), false // a report not yet whole
		case s[0] == 0x1b:
			// Another sequence, passed over to its end.
			s = s[1:]
			if len(s) > 0 && (s[0] == '[' || s[0] == 'O') {
				i := strings.IndexFunc(s[1:], func(r rune) bool { return r >= 0x40 && r <= 0x7e })
				if i < 0 {
					return out, nil, false
				}
				s = s[i+2:]
			}
		case s[0] == '\r' || (s[0] >= 0x20 && s[0] < 0x7f):
			out, s = append(out, click{row: -1, key: rune(s[0])}), s[1:]
		default:
			s = s[1:]
		}
	}
	return out, nil, false
}

// mouse is one SGR report of the mouse, its button and cell: a press of
// the first button, or a turn of the wheel.
func mouse(report string) (click, bool) {
	f := strings.Split(report, ";")
	if len(f) != 3 {
		return click{}, false
	}
	b, e1 := strconv.Atoi(f[0])
	x, e2 := strconv.Atoi(f[1])
	y, e3 := strconv.Atoi(f[2])
	if e1 != nil || e2 != nil || e3 != nil {
		return click{}, false
	}
	switch b {
	case pressed:
		return click{row: y - 1, col: x - 1}, true
	case wheelUp:
		return click{row: -1, wheel: -wheelRows}, true
	case wheelDown:
		return click{row: -1, wheel: wheelRows}, true
	}
	return click{}, false
}
