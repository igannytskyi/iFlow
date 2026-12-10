// Package rex carries iFlow's tasks in Rex, the terminal of sessions, tabs
// and panes, by Rex's own means. Each task is a session of its own,
// labelled with its project and its name; each area of its path a tab of
// it, labelled with the area, which marks it done as it is passed. A tab
// holds the area's own pane — what the area made, each part of it opened
// with a click, its question answered and its stop mended there — and
// what works in the area beside it: the chat in the specification's, a
// pane for each unit's agent in the execution's, the checks in the
// assurance's, the project's git in the landing's. A document opens in a
// pane floating over the tab. Every pane is iflow itself (iflow rex
// --pane), telling Rex how it stands by the Program Status Protocol, so
// that Rex shows on each tab, in its list of sessions and on the phone
// what works, what waits for the person and what failed. It speaks to Rex
// only through the rex program's API (rex api call), as the server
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

// pane is a tiled block of a tab: its label and its share of the tab.
type pane struct {
	id, label     string
	width, height float64
}

// panes is a tab's tiled blocks.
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

// beside is where a new pane goes among ps: in the largest, side by side
// where it is wider than tall on the screen, one over the other where not.
func beside(ps []pane) (anchor, direction string) {
	largest := slices.MaxFunc(ps, func(a, b pane) int { return cmp.Compare(a.width*a.height, b.width*b.height) })
	if largest.width*wide >= largest.height {
		return largest.id, "horizontal"
	}
	return largest.id, "vertical"
}

// Areas are the areas of the path, by their number, as their tabs name
// them.
var Areas = [7]string{1: "spec", 2: "plan", 3: "admit", 4: "execute", 5: "assure", 6: "land"}

// TabOf is the label of area n's tab, done or not: its number and its
// name, and a mark where the area is passed.
func TabOf(n int, done bool) string {
	label := fmt.Sprintf("%d %s", n, Areas[n])
	if done {
		label += " ✓"
	}
	return label
}

// areaOfTab is the area a tab's label names, 0 where it names none.
func areaOfTab(label string) int {
	for n := 1; n <= 6; n++ {
		if label == TabOf(n, false) || label == TabOf(n, true) {
			return n
		}
	}
	return 0
}

// The panes iflow is, by what each shows.
const (
	PaneArea  = "area"
	PaneChat  = "chat"
	PaneWho   = "who"
	PaneDoc   = "doc"
	PaneCosts = "costs"
	PaneAsk   = "ask"
)

// pane is a block that is iflow showing kind of a task.
func paneOf(iflow, label, kind string, args ...string) layout {
	return layout{Block: &block{Flavor: terminal, Label: label, Options: options{
		Command: append([]string{iflow, "rex", "--pane", kind}, args...),
		Shell:   "none",
	}}}
}

// assurer is the who of the assurance's checks, as its console names it.
const assurer = "5 assurance"

// areaWho is a who that is an area, not a unit's agent.
var areaWho = regexp.MustCompile(`^[1-6] `)

// tabs is the tabs of the task in dir, area by area, each with its layout:
// the area's own pane, and beside it the chat in the specification's, the
// checks in the assurance's, the project's git in the landing's where
// lazygit is given.
func tabs(iflow, lazygit, dir string) [7]layout {
	var out [7]layout
	area := func(n int) layout { return paneOf(iflow, Areas[n], PaneArea, dir, fmt.Sprint(n)) }
	side := func(n int, ratio float64, other layout) layout {
		return layout{Split: &split{Direction: "horizontal", Ratio: ratio, Before: area(n), After: other}}
	}
	for n := 1; n <= 6; n++ {
		out[n] = area(n)
	}
	out[1] = side(1, 0.55, paneOf(iflow, PaneChat, PaneChat, dir))
	out[5] = side(5, 0.4, paneOf(iflow, "checks", PaneWho, filepath.Join(dir, artifact.ConsoleDir, console.Name(assurer))))
	if lazygit != "" {
		out[6] = side(6, 0.4, layout{Block: &block{Flavor: terminal, Label: "git", Options: options{
			Command: []string{lazygit}, Shell: "none", Cwd: projectOf(dir),
		}}})
	}
	return out
}

// SessionOf is the label of the session of the change in dir: its
// project's name and its own.
func SessionOf(dir string) string {
	return filepath.Base(projectOf(dir)) + " · " + filepath.Base(dir)
}

// changeOfSession is the name of the change a session's label names.
func changeOfSession(label string) string {
	_, name, ok := strings.Cut(label, " · ")
	if !ok {
		return label
	}
	return name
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

// Open opens the task of the change in dir: its session, made where there
// is none, a tab for each area it does not hold yet — the first focused
// where focus is asked, the others made behind it — and in the
// execution's tab a pane for each unit's agent that works, beside the
// largest there is. It gives the session and what it made.
func (c CLI) Open(ctx context.Context, iflow, lazygit, dir string, focus bool) (string, []string, error) {
	session, err := c.Session(ctx, SessionOf(dir))
	if err != nil {
		return "", nil, err
	}
	view, err := c.view(ctx, session)
	if err != nil {
		return session, nil, err
	}
	had := [7]bool{}
	for _, w := range view.Windows {
		had[areaOfTab(w.Label)] = true
	}
	layouts := tabs(iflow, lazygit, dir)
	var made []string
	for n := 1; n <= 6; n++ {
		if had[n] {
			continue
		}
		if err := c.api(ctx, "session.new_window", newWindow{Session: session, Label: TabOf(n, false), Layout: layouts[n], Focus: focus && n == 1}, nil); err != nil {
			return session, made, err
		}
		made = append(made, TabOf(n, false))
	}
	if len(made) > 0 {
		if view, err = c.view(ctx, session); err != nil {
			return session, made, err
		}
	}
	if err := c.arrange(ctx, session); err != nil {
		return session, made, err
	}
	i := slices.IndexFunc(view.Windows, func(w window) bool { return areaOfTab(w.Label) == 4 })
	if i < 0 {
		return session, made, nil
	}
	ps := view.Windows[i].panes()
	box := filepath.Join(dir, artifact.ConsoleDir)
	for _, who := range console.Whos(box) {
		if areaWho.MatchString(who) || slices.ContainsFunc(ps, func(p pane) bool { return p.label == who }) {
			continue
		}
		units := slices.DeleteFunc(slices.Clone(ps), func(p pane) bool { return p.label == Areas[4] })
		anchor, direction, ratio := "", "vertical", 0.35 // the first under the area's own pane
		if len(units) > 0 {
			anchor, direction = beside(units)
			ratio = 0.5
		} else if j := slices.IndexFunc(ps, func(p pane) bool { return p.label == Areas[4] }); j >= 0 {
			anchor = ps[j].id
		}
		if anchor == "" {
			break
		}
		var added struct {
			Blocks []string `json:"block_ids"`
		}
		if err := c.api(ctx, "session.new_split", newSplit{Session: session, Anchor: anchor, Direction: direction, Side: "after", Ratio: ratio,
			Layout: paneOf(iflow, who, PaneWho, filepath.Join(box, console.Name(who)))}, &added); err != nil {
			return session, made, err
		}
		made = append(made, who)
		for _, id := range added.Blocks {
			ps = append(ps, pane{id: id, label: who, width: 1, height: 1})
		}
		if view, err = c.view(ctx, session); err == nil {
			ps = view.Windows[i].panes()
		}
	}
	return session, made, nil
}

// arrange puts the tabs of a task's areas back in the order of the path,
// where Rex moved them — as it moves a tab it labels again to the end —
// the others after them.
func (c CLI) arrange(ctx context.Context, session string) error {
	v, err := c.view(ctx, session)
	if err != nil {
		return err
	}
	order := func(w window) int { return cmp.Or(areaOfTab(w.Label), 7) }
	if slices.IsSortedFunc(v.Windows, func(a, b window) int { return cmp.Compare(order(a), order(b)) }) {
		return nil
	}
	sorted := slices.SortedStableFunc(slices.Values(v.Windows), func(a, b window) int { return cmp.Compare(order(a), order(b)) })
	for _, w := range sorted {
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

// Here is the pane iflow runs in, as Rex tells its terminals: its session
// and its block, and the rex program it acts on Rex with.
type Here struct {
	CLI
	Session, Block string
	// Iflow is the iflow program, which the panes it opens run.
	Iflow string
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

// Float opens what over the pane's tab, in a pane floating over most of
// it, focused.
func (h Here) Float(ctx context.Context, what layout) error {
	w, _, err := h.tab(ctx)
	if err != nil {
		return err
	}
	return h.api(ctx, "session.new_layer", newLayer{Session: h.Session, Window: w.ID, Bounds: [4]float64{0.06, 0.05, 0.88, 0.9}, Layout: what, Focus: true}, nil)
}

// Sink closes the floating layer the pane is in, and the pane with it.
func (h Here) Sink(ctx context.Context) error {
	_, l, err := h.tab(ctx)
	if err != nil {
		return err
	}
	return h.api(ctx, "session.close_layer", layerRef{Session: h.Session, Layer: l.ID}, nil)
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

// Label labels the pane's tab.
func (h Here) Label(ctx context.Context, label string) error {
	w, _, err := h.tab(ctx)
	if err != nil || w.Label == label {
		return err
	}
	if err := h.api(ctx, "session.set_window_label", windowLabel{Session: h.Session, Window: w.ID, Label: label}, nil); err != nil {
		return err
	}
	return h.arrange(ctx, h.Session)
}

// Browse opens url where the person is: on the machine of the Rex app
// they look through.
func (h Here) Browse(ctx context.Context, url string) error {
	_, err := h.call(ctx, []string{"open", url}, nil)
	return err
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

// Named is the change of the projects a task's session, labelled label, is
// the task of: the change of the project and the name it gives, or of the
// name alone. Two changes it does not tell apart are said to be so.
func Named(projects []protocol.Project, label string) (protocol.Change, error) {
	name := changeOfSession(label)
	var found []protocol.Change
	for _, p := range projects {
		for _, c := range p.Changes {
			if SessionOf(c.Dir) == label || filepath.Base(c.Dir) == label {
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
