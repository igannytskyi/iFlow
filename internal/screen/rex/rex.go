// Package rex carries iFlow's intents in Rex, the terminal of sessions,
// tabs and panes, by Rex's own means. Every intent still open is a tab of
// one session, iFlow, the tabs in the order the intents are listed in. A
// tab is four panes: the intents of every project on the left, this one's
// marked, its documents beneath it; the chat with the model about it,
// where its questions are asked and answered; the git of its worktree,
// where what its agents write is seen file by file as they write it; and
// how its agents and checks go. A document opens in a pane floating over
// the tab. A click on an intent shows its tab on the person's Rex. Every
// pane but the git is iflow itself (iflow rex --pane); only the chat tells
// Rex of the intent, by the Program Status Protocol, and only when the
// person is needed. It speaks to Rex only through the rex program's API
// (rex api call), as the server describes it; nothing of Rex is in the
// core.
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

	"github.com/igannytskyi/iflow/internal/service/protocol"
)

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
		// PathPrepend is put at the front of the program's PATH.
		PathPrepend []string `json:"path_prepend,omitempty"`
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
		Windows []window `json:"windows"`
	}
	window struct {
		ID     string  `json:"window_id"`
		Label  string  `json:"label"`
		Layers []layer `json:"layers"`
	}
	layer struct {
		ID     string `json:"layer_id"`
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
	newSplit struct {
		Session   string  `json:"session_id"`
		Anchor    string  `json:"anchor_id"`
		Direction string  `json:"direction"`
		Side      string  `json:"side"`
		Ratio     float64 `json:"ratio"`
		Layout    layout  `json:"layout"`
	}
	newLayer struct {
		Session string     `json:"session_id"`
		Window  string     `json:"window_id"`
		Bounds  [4]float64 `json:"bounds"`
		Layout  layout     `json:"layout"`
		Focus   bool       `json:"focus"`
	}
	layerRef struct {
		Session string `json:"session_id"`
		Layer   string `json:"layer_id"`
	}
	blockRef struct {
		Session string `json:"session_id"`
		Block   string `json:"block_id"`
	}
	moveWindow struct {
		Session string `json:"session_id"`
		Window  string `json:"window_id"`
	}
	windowLabel struct {
		Session string `json:"session_id"`
		Window  string `json:"window_id"`
		Label   string `json:"label"`
	}
)

// More of the Rex server's methods called here.
type (
	closeWindow struct {
		Session string `json:"session_id"`
		Window  string `json:"window_id"`
	}
	clientList struct {
		Clients []struct {
			ID   string `json:"client_id"`
			Info struct {
				Kind string `json:"kind"`
			} `json:"info"`
		} `json:"clients"`
	}
	perform struct {
		Client string `json:"client_id"`
		Action string `json:"action"`
		Args   any    `json:"args,omitempty"`
	}
	selected struct {
		Session string `json:"session_id"`
		Window  string `json:"window_id"`
	}
)

// Workbench is the label of the session every intent is a tab of.
const Workbench = "iFlow"

// The panes iflow is, by what each shows.
const (
	PaneIntents  = "intents"
	PaneChat     = "chat"
	PaneChanges  = "changes"
	PaneProgress = "progress"
	PanePhases   = "phases"
	PaneDoc      = "doc"
	PaneNew      = "new"
)

// The labels of an intent's panes.
const (
	labelIntents  = "Intents"
	labelChat     = "Chat"
	labelChanges  = "Changes"
	labelProgress = "Progress"
	labelPhases   = "Phases"
)

// Program is the iflow program Rex's panes run, and the PATH they find
// their tools on — lazygit, glow — which is the one iflow rex was begun
// with, not Rex's server's own.
type Program struct {
	Bin  string
	Path []string
}

// run is a block running argv, found on the program's PATH.
func (p Program) run(label string, argv ...string) layout {
	return layout{Block: &block{Flavor: terminal, Label: label, Options: options{Command: argv, Shell: "none", PathPrepend: p.Path}}}
}

// paneOf is a block that is iflow showing kind of an intent.
func paneOf(iflow Program, label, kind string, args ...string) layout {
	return iflow.run(label, append([]string{iflow.Bin, "rex", "--pane", kind}, args...)...)
}

// The shares of an intent's tab: the left column of the whole width, the
// intents' list of its height, over how the intent's areas stand and what
// it spent; the chat of what is left; and the git of the right column's
// height.
const (
	listShare    = 0.20
	intentsShare = 0.5
	chatShare    = 0.375
	changesShare = 0.62
)

// tabOf is the layout of the tab of the intent in dir: the intents on the
// left over its areas and costs, the chat beside them, and on the right
// its git over how it goes.
func tabOf(iflow Program, dir string) layout {
	side := func(direction string, ratio float64, before, after layout) layout {
		return layout{Split: &split{Direction: direction, Ratio: ratio, Before: before, After: after}}
	}
	return side("horizontal", listShare,
		side("vertical", intentsShare, paneOf(iflow, labelIntents, PaneIntents, dir), paneOf(iflow, labelPhases, PanePhases, dir)),
		side("horizontal", chatShare, paneOf(iflow, labelChat, PaneChat, dir),
			side("vertical", changesShare, paneOf(iflow, labelChanges, PaneChanges, dir),
				paneOf(iflow, labelProgress, PaneProgress, dir))))
}

// TabsOf is the label of each intent's tab, by its folder: its name, or,
// where two intents shown have the same, its project's name and its own.
func TabsOf(shown []Shown) map[string]string {
	named := map[string]int{}
	for _, s := range shown {
		named[filepath.Base(s.Dir)]++
	}
	out := map[string]string{}
	for _, s := range shown {
		label := filepath.Base(s.Dir)
		if named[label] > 1 {
			label = filepath.Base(s.Project) + "/" + label
		}
		out[s.Dir] = label
	}
	return out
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

// Open lays out the workbench for the intents shown, in their order: a tab
// for each that has none, made behind the one shown; the tab of each
// intent no longer shown — landed, or closed — closed; the tabs put in
// the order of the list. It gives the session and the tabs it made.
func (c CLI) Open(ctx context.Context, iflow Program, shown []Shown) (string, []string, error) {
	session, err := c.Session(ctx, Workbench)
	if err != nil {
		return "", nil, err
	}
	view, err := c.view(ctx, session)
	if err != nil {
		return session, nil, err
	}
	labels := TabsOf(shown)
	wanted := map[string]bool{}
	for _, l := range labels {
		wanted[l] = true
	}
	had := map[string]bool{}
	for _, w := range view.Windows {
		had[w.Label] = true
		if !wanted[w.Label] {
			if err := c.api(ctx, "session.close_window", closeWindow{Session: session, Window: w.ID}, nil); err != nil {
				return session, nil, err
			}
		}
	}
	var made []string
	for _, s := range shown {
		if had[labels[s.Dir]] {
			continue
		}
		if err := c.api(ctx, "session.new_window", newWindow{Session: session, Label: labels[s.Dir], Layout: tabOf(iflow, s.Dir)}, nil); err != nil {
			return session, made, err
		}
		made = append(made, labels[s.Dir])
	}
	return session, made, c.arrange(ctx, session, shown)
}

// arrange puts the workbench's tabs in the order of the intents shown,
// where they are not: Rex adds a tab, and moves one labelled again, to
// the end.
func (c CLI) arrange(ctx context.Context, session string, shown []Shown) error {
	v, err := c.view(ctx, session)
	if err != nil {
		return err
	}
	labels := TabsOf(shown)
	at := map[string]int{}
	for i, s := range shown {
		at[labels[s.Dir]] = i
	}
	order := func(a, b window) int { return cmp.Compare(at[a.Label], at[b.Label]) }
	if slices.IsSortedFunc(v.Windows, order) {
		return nil
	}
	for _, w := range slices.SortedStableFunc(slices.Values(v.Windows), order) {
		if err := c.api(ctx, "session.move_window", moveWindow{Session: session, Window: w.ID}, nil); err != nil {
			return err
		}
	}
	return nil
}

// view is how session stands: its tabs, their layers and panes.
func (c CLI) view(ctx context.Context, session string) (sessionView, error) {
	var v sessionView
	err := c.api(ctx, "session.view", sessionRef{Session: session}, &v)
	return v, err
}

// Tab is the workbench's session and its tab labelled label.
func (c CLI) Tab(ctx context.Context, label string) (session, tab string, err error) {
	if session, err = c.Session(ctx, Workbench); err != nil {
		return "", "", err
	}
	v, err := c.view(ctx, session)
	if err != nil {
		return "", "", err
	}
	i := slices.IndexFunc(v.Windows, func(w window) bool { return w.Label == label })
	if i < 0 {
		return "", "", fmt.Errorf("the workbench has no tab %s yet", label)
	}
	return session, v.Windows[i].ID, nil
}

// Show shows the tab labelled label of the workbench on every Rex app
// attached: Rex keeps the tab each app shows apart, and the app, asked,
// selects it. A pane cannot tell which app it was clicked in.
func (c CLI) Show(ctx context.Context, label string) error {
	session, tab, err := c.Tab(ctx, label)
	if err != nil {
		return err
	}
	var list clientList
	if err := c.api(ctx, "client.list", struct{}{}, &list); err != nil {
		return err
	}
	var errs []error
	for _, cl := range list.Clients {
		if cl.Info.Kind != "app" {
			continue
		}
		errs = append(errs, c.api(ctx, "client.perform", perform{Client: cl.ID, Action: "session.select",
			Args: selected{Session: session, Window: tab}}, nil))
	}
	return errors.Join(errs...)
}

// Here is the pane iflow runs in, as Rex tells its terminals: its session
// and its block, and the rex program it acts on Rex with.
type Here struct {
	CLI
	Session, Block string
	// Iflow is the iflow program, which the panes it opens run.
	Iflow Program
}

// Holding is the session holding block: Rex tells a terminal its block,
// not its session.
func (c CLI) Holding(ctx context.Context, block string) (string, error) {
	var list sessions
	if err := c.api(ctx, "session.list", struct{}{}, &list); err != nil {
		return "", err
	}
	for _, s := range list.Sessions {
		v, err := c.view(ctx, s.ID)
		if err != nil {
			continue
		}
		for _, w := range v.Windows {
			for _, l := range w.Layers {
				for _, b := range l.Blocks {
					if b.ID == block {
						return s.ID, nil
					}
				}
			}
		}
	}
	return "", fmt.Errorf("no session of Rex holds %s", block)
}

// tab is the tab the pane is in, and the layer.
func (h Here) tab(ctx context.Context) (window, layer, error) {
	v, err := h.view(ctx, h.Session)
	if err != nil {
		return window{}, layer{}, err
	}
	for _, w := range v.Windows {
		for _, l := range w.Layers {
			if slices.ContainsFunc(l.Blocks, func(b struct {
				ID    string `json:"block_id"`
				Label string `json:"label"`
			}) bool {
				return b.ID == h.Block
			}) {
				return w, l, nil
			}
		}
	}
	return window{}, layer{}, fmt.Errorf("Rex shows no pane %s", h.Block)
}

// The bounds of a pane floated over a tab: most of it, the tab's edges
// left in sight.
var floating = [4]float64{0.08, 0.06, 0.84, 0.88}

// Float opens what over the pane's tab, in a pane floating over most of
// it, focused. It closes with what runs in it.
func (h Here) Float(ctx context.Context, what layout) error {
	w, _, err := h.tab(ctx)
	if err != nil {
		return err
	}
	return h.api(ctx, "session.new_layer", newLayer{Session: h.Session, Window: w.ID, Bounds: floating, Layout: what, Focus: true}, nil)
}

// Focus focuses the pane of the tab labelled label.
func (h Here) Focus(ctx context.Context, label string) error {
	w, _, err := h.tab(ctx)
	if err != nil {
		return err
	}
	for _, p := range w.panes() {
		if p.label == label {
			return h.api(ctx, "session.focus_block", blockRef{Session: h.Session, Block: p.id}, nil)
		}
	}
	return fmt.Errorf("the tab has no pane %s", label)
}

// pane is a tiled block of a tab: its id and its label.
type pane struct{ id, label string }

// panes is a tab's tiled blocks.
func (w window) panes() []pane {
	var out []pane
	for _, l := range w.Layers {
		if l.Kind != "tiled" {
			continue
		}
		for _, b := range l.Blocks {
			out = append(out, pane{b.ID, b.Label})
		}
	}
	return out
}

// Shown is an intent to show, and the project it is of.
type Shown struct {
	Project, Dir string
}

// Follow lays out the workbench, until ctx ends, for the intents shown
// names — asked again every so often, as intents begin, stop and land.
// said is told each tab made.
func (c CLI) Follow(ctx context.Context, iflow Program, shown func(context.Context) ([]Shown, error), every time.Duration, said func(tab string)) error {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		all, err := shown(ctx)
		if err != nil {
			return err
		}
		_, made, err := c.Open(ctx, iflow, all)
		for _, t := range made {
			said(t)
		}
		if err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
	}
}

// Open is the intents to show at where, as the service lists its
// projects, project by project: where a change, that change; where a
// project, each of its intents still open — carried now, or stopped and
// waiting to be carried on; where "", those of every project. ok is false
// where where is neither.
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

// Known is the change of the projects in dir, where it is one.
func Known(projects []protocol.Project, dir string) (protocol.Change, error) {
	for _, p := range projects {
		for _, c := range p.Changes {
			if c.Dir == dir {
				return c, nil
			}
		}
	}
	return protocol.Change{}, fmt.Errorf("no project of the service has a change %s", dir)
}
