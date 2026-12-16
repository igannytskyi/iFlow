// Package console is where the commands a run starts say what they say,
// as they say it: one file for each who — a unit's agent, the assurance,
// the landing — appended to as its commands run, each command opened with
// what it is and closed with how it ended. A person follows a file live,
// in any terminal, and sees who is doing what; nothing reads it back to
// decide anything. It knows nothing of the method: a who is a name.
package console

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Ext is the extension of a who's file.
const Ext = ".log"

// Console is a run's files, in the folder dir names once it is known: a
// run learns its folder as it goes.
type Console struct {
	dir func() string
	mu  sync.Mutex
}

// At is a console in the folder dir gives, "" while there is none yet.
func At(dir func() string) *Console { return &Console{dir: dir} }

type consoleKey struct{}
type whoKey struct{}
type quietKey struct{}

// With is ctx whose commands say what they say in c.
func With(ctx context.Context, c *Console) context.Context {
	return context.WithValue(ctx, consoleKey{}, c)
}

// As is ctx whose commands are who's.
func As(ctx context.Context, who string) context.Context {
	return context.WithValue(ctx, whoKey{}, who)
}

// Quiet is ctx whose commands write for a program, not a person: each is
// opened and closed in its who's file, and what it writes is left out, for
// who reads it to say.
func Quiet(ctx context.Context) context.Context {
	return context.WithValue(ctx, quietKey{}, true)
}

// file is who's file in ctx's console, opened to append, or nil where ctx
// has none or it cannot be written: a console is for a person to follow,
// and a command runs the same without it.
func file(ctx context.Context) *os.File {
	c, _ := ctx.Value(consoleKey{}).(*Console)
	if c == nil {
		return nil
	}
	dir := c.dir()
	if dir == "" {
		return nil
	}
	who, _ := ctx.Value(whoKey{}).(string)
	if who == "" {
		who = "iflow"
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil
	}
	f, err := os.OpenFile(filepath.Join(dir, Name(who)), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil
	}
	return f
}

// Name is who's file's name: who, with what cannot be in a file's name
// put as a dash.
func Name(who string) string {
	return strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == 0 || r == ':' {
			return '-'
		}
		return r
	}, who) + Ext
}

// Command opens cmd, run in dir, in its who's file: out is where it says
// what it says, and done closes it with how it ended. Where ctx has no
// console, out is nothing and done does nothing.
func Command(ctx context.Context, dir string, cmd []string) (out io.Writer, done func(passed bool, took time.Duration)) {
	f := file(ctx)
	if f == nil {
		return io.Discard, func(bool, time.Duration) {}
	}
	fmt.Fprintf(f, "\n$ %s\n  in %s, %s\n", strings.Join(cmd, " "), dir, time.Now().Format("15:04:05"))
	out = f
	if quiet, _ := ctx.Value(quietKey{}).(bool); quiet {
		out = io.Discard
	}
	return out, func(passed bool, took time.Duration) {
		how := "passed"
		if !passed {
			how = "failed"
		}
		fmt.Fprintf(f, "\n— %s in %s\n", how, took.Round(time.Millisecond))
		_ = f.Close()
	}
}

// Say writes a line of who's own, as an agent's step, to its file.
func Say(ctx context.Context, line string) {
	f := file(ctx)
	if f == nil {
		return
	}
	_, _ = io.WriteString(f, strings.TrimRight(line, "\n")+"\n")
	_ = f.Close()
}

// Whos is who has a file in the console in dir, by name.
func Whos(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() && filepath.Ext(e.Name()) == Ext {
			out = append(out, strings.TrimSuffix(e.Name(), Ext))
		}
	}
	return out
}
