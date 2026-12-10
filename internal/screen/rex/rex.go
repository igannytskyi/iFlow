// Package rex shows a project's tasks at work in Rex, the terminal of
// sessions, tabs and panes, by Rex's own means: the project is a session,
// each task a tab, and in it a pane for each who of the task's console —
// a unit's agent, an area — following what it says as it says it. A pane
// is added for a who as it begins, beside the largest there is. It speaks
// to Rex only through the rex program's API (rex api call), as the server
// describes it; nothing of Rex is in the core.
package rex

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/igannytskyi/iflow/internal/console"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// terminal is the kind of block Rex makes a terminal of.
const terminal = "com.superlogical.terminal.shell"

// bundled is where Rex for Mac keeps its rex program, outside any PATH.
const bundled = "/Applications/Rex.app/Contents/Helpers/Rex Server.rex/Contents/MacOS/rex"

// A Rex layout, as session.new_window and session.new_split take it: a
// block, or a split of two layouts.
type (
	layout struct {
		Block *block `json:"block,omitempty"`
	}
	block struct {
		Flavor  string  `json:"flavor"`
		Label   string  `json:"label,omitempty"`
		Options options `json:"options"`
	}
	options struct {
		Command []string `json:"command,omitempty"`
		Shell   string   `json:"shell,omitempty"`
		Login   bool     `json:"login"`
	}
)

// The arguments of the Rex server's methods called here, and what they
// answer, as rex api describe says.
type (
	sessionRef struct {
		Session string `json:"session_id"`
	}
	newSession struct {
		Label string `json:"label"`
	}
	newWindow struct {
		Session string `json:"session_id"`
		Label   string `json:"window_label"`
		Layout  layout `json:"layout"`
		Focus   bool   `json:"focus"`
	}
	newSplit struct {
		Session   string  `json:"session_id"`
		Anchor    string  `json:"anchor_id"`
		Direction string  `json:"direction"`
		Side      string  `json:"side"`
		Ratio     float64 `json:"ratio"`
		Layout    layout  `json:"layout"`
	}
	sessions struct {
		Sessions []struct {
			ID    string `json:"session_id"`
			Label string `json:"label"`
		} `json:"sessions"`
	}
	sessionView struct {
		Windows []window `json:"windows"`
	}
	window struct {
		ID     string  `json:"window_id"`
		Label  string  `json:"label"`
		Layers []layer `json:"layers"`
	}
	layer struct {
		Kind   string `json:"kind"`
		Layout node   `json:"layout"`
		Blocks []struct {
			ID    string `json:"block_id"`
			Label string `json:"label"`
		} `json:"blocks"`
	}
	node struct {
		Rect  [4]float64 `json:"rect"` // x, y, width, height, of the window's
		Block string     `json:"block_id"`
		Split *struct {
			Before node `json:"before"`
			After  node `json:"after"`
		} `json:"split"`
	}
)

// pane is a block of a tab: who it follows, and the share of the tab it
// takes.
type pane struct {
	id, label     string
	width, height float64
}

// panes is a tab's tiled blocks, each with its label and its share.
func (w window) panes() []pane {
	var out []pane
	for _, l := range w.Layers {
		if l.Kind != "tiled" {
			continue
		}
		labels := map[string]string{}
		for _, b := range l.Blocks {
			labels[b.ID] = b.Label
		}
		var walk func(n node)
		walk = func(n node) {
			if n.Split != nil {
				walk(n.Split.Before)
				walk(n.Split.After)
				return
			}
			if n.Block != "" {
				out = append(out, pane{id: n.Block, label: labels[n.Block], width: n.Rect[2], height: n.Rect[3]})
			}
		}
		walk(l.Layout)
	}
	return out
}

// wide is how much wider a tab is than tall, as a terminal's window
// usually is: a pane as wide as it is tall, in shares, is split side by
// side.
const wide = 1.6

// beside is where a new pane goes: in the largest there is, side by side
// where it is wider than tall on the screen, one over the other where not.
func beside(ps []pane) (anchor, direction string) {
	largest := slices.MaxFunc(ps, func(a, b pane) int { return cmp.Compare(a.width*a.height, b.width*b.height) })
	if largest.width*wide >= largest.height {
		return largest.id, "horizontal"
	}
	return largest.id, "vertical"
}

// follow is the block of a pane following who's file in a console.
func follow(file, who string) layout {
	return layout{Block: &block{Flavor: terminal, Label: who, Options: options{
		Command: []string{"tail", "-n", "+1", "-F", file},
		Shell:   "none",
	}}}
}

// CLI is the rex program: call runs it with args and what it reads, and
// gives what it printed.
type CLI struct {
	call func(ctx context.Context, args []string, in []byte) ([]byte, error)
}

// Find is the rex program: the one on the PATH, the one Rex says its
// terminals run (REX_BIN_DIR), or the one Rex for Mac keeps.
func Find(env func(string) string) (CLI, error) {
	var bin string
	if p, err := exec.LookPath("rex"); err == nil {
		bin = p
	} else if d := env("REX_BIN_DIR"); d != "" {
		bin = filepath.Join(d, "rex")
	} else if _, err := os.Stat(bundled); err == nil {
		bin = bundled
	}
	if bin == "" {
		return CLI{}, errors.New("no rex program was found: install Rex (https://www.superlogical.com/rex/docs/installation)")
	}
	return CLI{call: func(ctx context.Context, args []string, in []byte) ([]byte, error) {
		cmd := exec.CommandContext(ctx, bin, args...)
		cmd.Stdin = bytes.NewReader(in)
		var errb bytes.Buffer
		cmd.Stderr = &errb
		out, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("rex %s: %s", strings.Join(args, " "), strings.TrimSpace(cmp.Or(errb.String(), err.Error())))
		}
		return out, nil
	}}, nil
}

// api calls a method of the Rex server with args, and reads what it
// answers into out, where given.
func (c CLI) api(ctx context.Context, method string, args, out any) error {
	in, err := json.Marshal(args)
	if err != nil {
		return err
	}
	b, err := c.call(ctx, []string{"api", "call", method, "-"}, in)
	if err != nil || out == nil {
		return err
	}
	return json.Unmarshal(b, out)
}

// Session is the session labelled label, made where there is none.
func (c CLI) Session(ctx context.Context, label string) (string, error) {
	var list sessions
	if err := c.api(ctx, "session.list", struct{}{}, &list); err != nil {
		return "", err
	}
	for _, s := range list.Sessions {
		if s.Label == label {
			return s.ID, nil
		}
	}
	var made sessionRef
	if err := c.api(ctx, "session.create", newSession{Label: label}, &made); err != nil {
		return "", err
	}
	return made.Session, nil
}

// Show shows a task in its tab of session, labelled tab: made where there
// is none, with first, the task's own pane; then a pane for each who of
// its console — given by who, its file — that the tab does not show yet.
// It says the whos it added.
func (c CLI) Show(ctx context.Context, session, tab string, first layout, whos []string, file func(who string) string) ([]string, error) {
	var added []string
	for _, who := range append([]string{""}, whos...) {
		var view sessionView
		if err := c.api(ctx, "session.view", sessionRef{Session: session}, &view); err != nil {
			return added, err
		}
		i := slices.IndexFunc(view.Windows, func(w window) bool { return w.Label == tab })
		if i < 0 {
			if err := c.api(ctx, "session.new_window", newWindow{Session: session, Label: tab, Layout: first}, nil); err != nil {
				return added, err
			}
			if who == "" {
				continue
			}
			if err := c.api(ctx, "session.view", sessionRef{Session: session}, &view); err != nil {
				return added, err
			}
			if i = slices.IndexFunc(view.Windows, func(w window) bool { return w.Label == tab }); i < 0 {
				return added, fmt.Errorf("the tab %s was made and is not there", tab)
			}
		}
		if who == "" {
			continue
		}
		ps := view.Windows[i].panes()
		if slices.ContainsFunc(ps, func(p pane) bool { return p.label == who }) {
			continue
		}
		if len(ps) == 0 {
			return added, fmt.Errorf("the tab %s has no pane to put %s beside", tab, who)
		}
		anchor, direction := beside(ps)
		if err := c.api(ctx, "session.new_split", newSplit{Session: session, Anchor: anchor, Direction: direction,
			Side: "after", Ratio: 0.5, Layout: follow(file(who), who)}, nil); err != nil {
			return added, err
		}
		added = append(added, who)
	}
	return added, nil
}

// own is a task's own pane: iflow showing the path of the change in dir,
// and how it stands.
func own(iflow, dir string) layout {
	return layout{Block: &block{Flavor: terminal, Label: statusPane, Options: options{
		Command: []string{iflow, "rex", "--status", dir},
		Shell:   "none",
	}}}
}

// Shown is a change to show, and the project it is of.
type Shown struct {
	Project, Dir string
}

// Follow shows in Rex, until ctx ends, the changes shown names — asked
// again every so often, as runs begin and stop. Each project is a session,
// labelled with its folder's name; each change a tab of it, labelled with
// its own, its first pane its own — iflow showing its path and how it
// stands. said is told each pane added.
func (c CLI) Follow(ctx context.Context, iflow string, shown func(context.Context) ([]Shown, error), every time.Duration, said func(change, who string)) error {
	sessions := map[string]string{}
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		all, err := shown(ctx)
		if err != nil {
			return err
		}
		for _, s := range all {
			session, ok := sessions[s.Project]
			if !ok {
				if session, err = c.Session(ctx, filepath.Base(s.Project)); err != nil {
					return err
				}
				sessions[s.Project] = session
			}
			box := filepath.Join(s.Dir, artifact.ConsoleDir)
			added, err := c.Show(ctx, session, filepath.Base(s.Dir), own(iflow, s.Dir), console.Whos(box), func(who string) string {
				return filepath.Join(box, console.Name(who))
			})
			for _, who := range added {
				said(filepath.Base(s.Dir), who)
			}
			if err != nil {
				return err
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
	}
}

// Open is the changes to show at where, as the service lists its projects:
// where a change, that change; where a project, each of its changes still
// open — carried now, or stopped and waiting to be carried on; where "",
// those of every project. ok is false where where is neither.
func Open(projects []protocol.Project, where string) (shown []Shown, ok bool) {
	for _, p := range projects {
		if slices.ContainsFunc(p.Changes, func(c protocol.Change) bool { return c.Dir == where }) {
			return []Shown{{p.Path, where}}, true
		}
	}
	for _, p := range projects {
		if where != "" && p.Path != where {
			continue
		}
		ok = true
		for _, c := range p.Changes {
			if c.State == protocol.Carried || c.State == protocol.Stopped {
				shown = append(shown, Shown{p.Path, c.Dir})
			}
		}
	}
	return shown, ok || where == ""
}
