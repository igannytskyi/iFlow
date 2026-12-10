// Package rex carries iFlow's tasks in Rex, the terminal of sessions, tabs
// and panes, by Rex's own means. Each task is a session of its own, as Rex
// keeps each piece of work: its tabs are the task — the chat with the
// model beside its phases and what it cost — its specification and the
// rest of its documents, its diff, a tab for each who that works on it, a
// unit's agent or an area's checks, and the project's git where lazygit
// is there. Every pane is iflow itself (iflow rex --pane), telling Rex how
// it stands by the Program Status Protocol, so that Rex shows on each tab,
// in its list of sessions and on the phone what works, what waits for the
// person and what is done. It speaks to Rex only through the rex program's
// API (rex api call), as the server describes it; nothing of Rex is in
// the core.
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
	"regexp"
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

// A Rex layout, as session.new_window takes it: a block, or a split of
// two layouts.
type (
	layout struct {
		Block *block `json:"block,omitempty"`
		Split *split `json:"split,omitempty"`
	}
	split struct {
		Direction string  `json:"direction"` // horizontal: side by side; vertical: one over the other
		Ratio     float64 `json:"ratio"`     // the share of the first
		Before    layout  `json:"before"`
		After     layout  `json:"after"`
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
		Cwd     string   `json:"cwd,omitempty"`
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
	sessions struct {
		Sessions []struct {
			ID    string `json:"session_id"`
			Label string `json:"label"`
		} `json:"sessions"`
	}
	sessionView struct {
		Windows []struct {
			Label string `json:"label"`
		} `json:"windows"`
	}
)

// The tabs every task has, by their labels, in the order they are made;
// the tab of each who follows them, and git last.
const (
	tabTask = "task"
	tabSpec = "spec"
	tabDiff = "diff"
	tabGit  = "git"
)

// The panes iflow is, by what each shows.
const (
	PaneChat   = "chat"
	PanePhases = "phases"
	PaneCosts  = "costs"
	PaneDocs   = "docs"
	PaneDiff   = "diff"
	PaneWho    = "who"
)

// pane is a block that is iflow showing kind of a task.
func pane(iflow, kind string, args ...string) layout {
	return layout{Block: &block{Flavor: terminal, Label: kind, Options: options{
		Command: append([]string{iflow, "rex", "--pane", kind}, args...),
		Shell:   "none",
	}}}
}

// area is how an area names its who: its number, then its name.
var area = regexp.MustCompile(`^[1-6] `)

// WhoTab is the label of a who's tab: a unit's id as it is, an area's
// name without its number.
func WhoTab(who string) string { return area.ReplaceAllString(who, "") }

// tabs is the tabs of the task in dir, by their labels, in order, each
// with its layout: the chat beside the phases over the costs; the
// documents; the diff; a tab for each who of its console; and git where
// lazygit is given.
func tabs(iflow, lazygit, dir string) ([]string, map[string]layout) {
	order := []string{tabTask, tabSpec, tabDiff}
	out := map[string]layout{
		tabTask: {Split: &split{Direction: "horizontal", Ratio: 0.55,
			Before: pane(iflow, PaneChat, dir),
			After: layout{Split: &split{Direction: "vertical", Ratio: 0.6,
				Before: pane(iflow, PanePhases, dir),
				After:  pane(iflow, PaneCosts, dir)}}}},
		tabSpec: pane(iflow, PaneDocs, dir),
		tabDiff: pane(iflow, PaneDiff, dir),
	}
	box := filepath.Join(dir, artifact.ConsoleDir)
	for _, who := range console.Whos(box) {
		l := WhoTab(who)
		order = append(order, l)
		out[l] = pane(iflow, PaneWho, filepath.Join(box, console.Name(who)))
		out[l].Block.Label = l
	}
	if lazygit != "" {
		order = append(order, tabGit)
		out[tabGit] = layout{Block: &block{Flavor: terminal, Label: tabGit, Options: options{
			Command: []string{lazygit}, Shell: "none", Cwd: filepath.Dir(filepath.Dir(dir)),
		}}}
	}
	return order, out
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

// Label is the label of the session id.
func (c CLI) Label(ctx context.Context, id string) (string, error) {
	var list sessions
	if err := c.api(ctx, "session.list", struct{}{}, &list); err != nil {
		return "", err
	}
	for _, s := range list.Sessions {
		if s.ID == id {
			return s.Label, nil
		}
	}
	return "", fmt.Errorf("Rex has no session %s", id)
}

// Open opens the task of the change in dir: its session, labelled with the
// change's name, made where there is none, and each of its tabs it does
// not hold yet — the task's own tab focused where focus is asked, the
// others made behind it. It gives the session and the tabs it made.
func (c CLI) Open(ctx context.Context, iflow, lazygit, dir string, focus bool) (string, []string, error) {
	session, err := c.Session(ctx, filepath.Base(dir))
	if err != nil {
		return "", nil, err
	}
	var view sessionView
	if err := c.api(ctx, "session.view", sessionRef{Session: session}, &view); err != nil {
		return session, nil, err
	}
	had := map[string]bool{}
	for _, w := range view.Windows {
		had[w.Label] = true
	}
	order, layouts := tabs(iflow, lazygit, dir)
	var made []string
	for _, l := range order {
		if had[l] {
			continue
		}
		if err := c.api(ctx, "session.new_window", newWindow{Session: session, Label: l, Layout: layouts[l], Focus: focus && l == tabTask}, nil); err != nil {
			return session, made, err
		}
		made = append(made, l)
	}
	return session, made, nil
}

// Shown is a change to show, and the project it is of.
type Shown struct {
	Project, Dir string
}

// Follow opens in Rex, until ctx ends, each task shown names — asked again
// every so often, as runs begin and stop, and as a task's whos begin to
// work. said is told each tab made.
func (c CLI) Follow(ctx context.Context, iflow, lazygit string, shown func(context.Context) ([]Shown, error), every time.Duration, said func(change, tab string)) error {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		all, err := shown(ctx)
		if err != nil {
			return err
		}
		for _, s := range all {
			_, made, err := c.Open(ctx, iflow, lazygit, s.Dir, false)
			for _, t := range made {
				said(filepath.Base(s.Dir), t)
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

// Named is the change of the projects whose name is name: what a task's
// session, labelled with its change's name, is the task of. Two changes of
// one name in two projects are not told apart, and said so.
func Named(projects []protocol.Project, name string) (protocol.Change, error) {
	var found []protocol.Change
	for _, p := range projects {
		for _, c := range p.Changes {
			if filepath.Base(c.Dir) == name {
				found = append(found, c)
			}
		}
	}
	switch len(found) {
	case 0:
		return protocol.Change{}, fmt.Errorf("no project of the service has a change %s", name)
	case 1:
		return found[0], nil
	}
	return protocol.Change{}, fmt.Errorf("%d projects have a change %s; name its folder", len(found), name)
}
