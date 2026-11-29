package ui

import (
	"fmt"
	"image"
	"slices"
	"strings"

	"gioui.org/gesture"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget/material"

	"github.com/igannytskyi/iflow/internal/flow"
	"github.com/igannytskyi/iflow/internal/harness"
	"github.com/igannytskyi/iflow/internal/protocol"
	"github.com/igannytskyi/iflow/internal/service"
	"github.com/igannytskyi/iflow/internal/workspace"
)

// A task is shown in panes, as a terminal of panes shows its sessions: the
// window under the task is divided into titled panes side by side, each
// showing one thing — the path, a unit's agent, what a unit changed, the
// costs — and each split, maximised or closed in place. Which pane shows
// what, and how they are divided, is kept per task while the window is
// open.

// paneKind is what a pane shows.
type paneKind string

const (
	panePath  paneKind = "Path"  // the path's areas, and the one open
	paneSpec  paneKind = "Spec"  // the specification, and what the person answers it
	paneAgent paneKind = "Agent" // what a unit's agent did, step by step
	paneDiff  paneKind = "Diff"  // what a unit changed, file by file
	paneCosts paneKind = "Costs" // what the task cost, and the panel beside it
	paneChat  paneKind = "Chat"  // the conversation about the task
)

// paneKinds is every kind, in the order a pane's title offers them.
var paneKinds = []paneKind{panePath, paneSpec, paneAgent, paneDiff, paneCosts, paneChat}

// pane is one leaf: what it shows, and for a unit's pane which unit — ""
// for the one at work, or the last.
type pane struct {
	id   int
	kind paneKind
	unit string

	hover gesture.Hover // the pointer on its title
}

// tile is a pane, or two tiles divided side by side (Horizontal) or one
// over the other (Vertical), the first taking ratio of the room.
type tile struct {
	pane  *pane
	axis  layout.Axis
	ratio float32
	a, b  *tile

	drag  gesture.Drag
	from  float32
	start float32
}

// panes is how one task's panes stand: the tiles, and the pane maximised
// over them, if any.
type panes struct {
	root   *tile
	maxed  *pane
	nextID int
	// focus is the pane the keys act on: the one last clicked or moved to.
	focus int
	// auto says the panes follow the task's stage, as they were laid for
	// autoKinds; the person dividing them their own way ends it.
	auto      bool
	autoKinds []paneKind
	// rects is where each pane was last laid, by its id, in the panes'
	// own frame: what moving the focus by direction goes by.
	rects map[int]image.Rectangle
}

// focused is the pane the keys act on: the one focused, or the first.
func (ps *panes) focused() *pane {
	leaves := ps.root.leaves()
	if ps.maxed != nil {
		return ps.maxed
	}
	for _, p := range leaves {
		if p.id == ps.focus {
			return p
		}
	}
	return leaves[0]
}

// cycle moves the focus to the next pane, or the one before, in reading
// order.
func (ps *panes) cycle(by int) {
	leaves := ps.root.leaves()
	i := slices.Index(leaves, ps.focused())
	ps.focus = leaves[(i+by+len(leaves))%len(leaves)].id
}

// toward moves the focus to the nearest pane in a direction — dx, dy of
// -1, 0 or 1 — from the focused one, as the panes were last laid.
func (ps *panes) toward(dx, dy int) {
	from, ok := ps.rects[ps.focused().id]
	if !ok {
		return
	}
	c := from.Min.Add(from.Max).Div(2)
	best, bestD := 0, 0
	for id, r := range ps.rects {
		if id == ps.focused().id {
			continue
		}
		// Beyond the focused pane's edge, in the direction asked.
		if dx > 0 && r.Min.X < from.Max.X || dx < 0 && r.Max.X > from.Min.X ||
			dy > 0 && r.Min.Y < from.Max.Y || dy < 0 && r.Max.Y > from.Min.Y {
			continue
		}
		o := r.Min.Add(r.Max).Div(2).Sub(c)
		d := o.X*o.X + o.Y*o.Y
		if best == 0 || d < bestD {
			best, bestD = id, d
		}
	}
	if best != 0 {
		ps.focus = best
	}
}

func (ps *panes) leaf(kind paneKind) *tile {
	ps.nextID++
	return &tile{pane: &pane{id: ps.nextID, kind: kind}}
}

// A task's panes follow what the task needs now, until the person divides
// them their own way: while the specification is written or waits for
// them, the path and the specification; while units are carried, the path,
// the agent at work and what it changed; once it has ended, the path and
// what it changed. Nothing else opens unasked: the conversation when the
// person asks, the costs when they choose them. A split, a close, a kind
// switched or a pane opened makes the panes the person's, and they stay as
// the person left them.

// stageKinds is the panes the task needs where it stands: the path first,
// then what this stage is read in.
func stageKinds(s shown) []paneKind {
	switch {
	case s.live && s.v.Question != "":
		return []paneKind{panePath, paneSpec}
	case s.status[4] == flow.Working || s.status[4] == flow.Failed && s.status[5] == flow.Idle:
		return []paneKind{panePath, paneAgent, paneDiff}
	case s.status[1] == flow.Working || s.status[2] == flow.Working:
		return []paneKind{panePath, paneSpec}
	case s.status[4] == flow.Done:
		return []paneKind{panePath, paneDiff}
	}
	return []paneKind{panePath, paneSpec}
}

// staged is panes of kinds: the first on the left, the rest one over
// another on the right.
func staged(kinds []paneKind) *panes {
	ps := &panes{auto: true, autoKinds: kinds}
	right := ps.leaf(kinds[len(kinds)-1])
	for i := len(kinds) - 2; i >= 1; i-- {
		right = &tile{axis: layout.Vertical, ratio: 0.5, a: ps.leaf(kinds[i]), b: right}
	}
	if len(kinds) == 1 {
		ps.root = ps.leaf(kinds[0])
		return ps
	}
	ps.root = &tile{axis: layout.Horizontal, ratio: 0.42, a: ps.leaf(kinds[0]), b: right}
	return ps
}

// follow lays the panes out for the stage the task is at, while they are
// not the person's; what each pane showed of which unit is kept by kind.
func (ps *panes) follow(s shown) {
	kinds := stageKinds(s)
	if !ps.auto || slices.Equal(kinds, ps.autoKinds) {
		return
	}
	*ps = *staged(kinds)
}

// own makes the panes the person's: they no longer follow the stage.
func (ps *panes) own() { ps.auto = false }

// shows says whether a pane of the task's shows kind.
func (ps *panes) shows(kind paneKind) bool {
	return slices.ContainsFunc(ps.root.leaves(), func(p *pane) bool { return p.kind == kind })
}

// open shows kind in a pane of its own, split off the last pane, where no
// pane shows it.
func (ps *panes) open(kind paneKind) {
	if ps.shows(kind) {
		return
	}
	ps.own()
	last := ps.root.leaves()
	id := last[len(last)-1].id
	ps.split(id, layout.Vertical)
	if t, _ := ps.root.find(ps.nextID, nil); t != nil {
		t.pane.kind = kind
	}
}

// find is the tile holding pane id, and its parent.
func (t *tile) find(id int, parent *tile) (*tile, *tile) {
	if t.pane != nil {
		if t.pane.id == id {
			return t, parent
		}
		return nil, nil
	}
	if f, par := t.a.find(id, t); f != nil {
		return f, par
	}
	return t.b.find(id, t)
}

// leaves is every pane, in reading order.
func (t *tile) leaves() []*pane {
	if t.pane != nil {
		return []*pane{t.pane}
	}
	return append(t.a.leaves(), t.b.leaves()...)
}

// split divides the pane id in two along axis; the new pane, after it,
// shows the next kind the task's panes do not show, or the same.
func (ps *panes) split(id int, axis layout.Axis) {
	t, _ := ps.root.find(id, nil)
	if t == nil {
		return
	}
	ps.own()
	shown := map[paneKind]bool{}
	for _, p := range ps.root.leaves() {
		shown[p.kind] = true
	}
	kind := t.pane.kind
	for _, k := range paneKinds {
		if !shown[k] {
			kind = k
			break
		}
	}
	old := &tile{pane: t.pane}
	next := ps.leaf(kind)
	next.pane.unit = t.pane.unit
	t.pane, t.axis, t.ratio, t.a, t.b = nil, axis, 0.5, old, next
	ps.maxed = nil
}

// close takes the pane id away, its neighbour taking its room; the last
// pane stays.
func (ps *panes) close(id int) {
	t, parent := ps.root.find(id, nil)
	if t == nil || parent == nil {
		return
	}
	ps.own()
	other := parent.a
	if other == t {
		other = parent.b
	}
	*parent = tile{pane: other.pane, axis: other.axis, ratio: other.ratio, a: other.a, b: other.b}
	if ps.maxed != nil && ps.maxed.id == id {
		ps.maxed = nil
	}
}

// maximise shows the pane id alone, or, maximised already, as it stood.
func (ps *panes) maximise(id int) {
	if ps.maxed != nil && ps.maxed.id == id {
		ps.maxed = nil
		return
	}
	if t, _ := ps.root.find(id, nil); t != nil {
		ps.maxed = t.pane
	}
}

// panesOf is the panes of the task p has on view.
func (u *UI) panesOf(p *project) *panes {
	if p.panes == nil {
		p.panes = map[string]*panes{}
	}
	key := p.selected
	ps, ok := p.panes[key]
	if !ok {
		if ps = u.keptPanes(p.path, key); ps == nil {
			ps = staged([]paneKind{panePath})
		}
		p.panes[key] = ps
	}
	return ps
}

// taskPanes lays the task's panes out, as cards on the window's ground.
func (u *UI) taskPanes(gtx C, p *project, s shown) D {
	ps := u.panesOf(p)
	ps.follow(s)
	ps.rects = map[int]image.Rectangle{}
	g := gtx.Dp(paneGap)
	inner := gtx
	inner.Constraints = layout.Exact(gtx.Constraints.Max.Sub(image.Pt(2*g, 2*g)))
	defer op.Offset(image.Pt(g, g)).Push(gtx.Ops).Pop()
	if ps.maxed != nil {
		u.paneFrame(inner, p, s, ps, ps.maxed, image.Point{})
	} else {
		u.tileLayout(inner, p, s, ps, ps.root, image.Point{})
	}
	return D{Size: gtx.Constraints.Max}
}

// tileLayout lays t out at origin, in the panes' own frame.
func (u *UI) tileLayout(gtx C, p *project, s shown, ps *panes, t *tile, origin image.Point) D {
	if t.pane != nil {
		return u.paneFrame(gtx, p, s, ps, t.pane, origin)
	}
	horizontal := t.axis == layout.Horizontal
	along := func(pt image.Point) int {
		if horizontal {
			return pt.X
		}
		return pt.Y
	}
	axis := gesture.Vertical
	if horizontal {
		axis = gesture.Horizontal
	}
	total := along(gtx.Constraints.Max)
	for {
		e, ok := t.drag.Update(gtx.Metric, gtx.Source, axis)
		if !ok {
			break
		}
		pos := e.Position.Y
		if horizontal {
			pos = e.Position.X
		}
		switch e.Kind {
		case pointer.Press:
			t.from, t.start = pos, t.ratio
		case pointer.Drag:
			if total > 0 {
				t.ratio = min(max(t.start+(pos-t.from)/float32(total), 0.15), 0.85)
			}
		case pointer.Release:
			u.acted = true // the division moved: kept with the rest
		}
	}
	h := gtx.Dp(handle)
	first := int(float32(total-h) * t.ratio)
	second := total - h - first
	size := func(n int) image.Point {
		if horizontal {
			return image.Pt(n, gtx.Constraints.Max.Y)
		}
		return image.Pt(gtx.Constraints.Max.X, n)
	}
	offset := func(n int) image.Point {
		if horizontal {
			return image.Pt(n, 0)
		}
		return image.Pt(0, n)
	}
	ag := gtx
	ag.Constraints = layout.Exact(size(first))
	u.tileLayout(ag, p, s, ps, t.a, origin)

	st := op.Offset(offset(first)).Push(gtx.Ops)
	bar := image.Rectangle{Max: size(h)}
	area := clip.Rect(bar).Push(gtx.Ops)
	if horizontal {
		pointer.CursorColResize.Add(gtx.Ops)
	} else {
		pointer.CursorRowResize.Add(gtx.Ops)
	}
	t.drag.Add(gtx.Ops)
	event.Op(gtx.Ops, t)
	area.Pop()
	// The boundary is the ground between two cards; taken hold of, it
	// shows a short bar where it is.
	if t.drag.Dragging() {
		thin := max(gtx.Dp(2), 2)
		mark := image.Rect(h/2-thin/2, bar.Max.Y/2-gtx.Dp(20), h/2+thin/2, bar.Max.Y/2+gtx.Dp(20))
		if !horizontal {
			mark = image.Rect(bar.Max.X/2-gtx.Dp(20), h/2-thin/2, bar.Max.X/2+gtx.Dp(20), h/2+thin/2)
		}
		paint.FillShape(gtx.Ops, u.p.Muted, clip.UniformRRect(mark, thin/2).Op(gtx.Ops))
	}
	st.Pop()

	st = op.Offset(offset(first + h)).Push(gtx.Ops)
	bg := gtx
	bg.Constraints = layout.Exact(size(second))
	u.tileLayout(bg, p, s, ps, t.b, origin.Add(offset(first+h)))
	st.Pop()
	return D{Size: gtx.Constraints.Max}
}

// paneKey is the prefix of the names of a pane's controls.
func paneKey(p *project, pn *pane) string {
	return fmt.Sprintf("pane/%s/%s/%d/", p.path, p.selected, pn.id)
}

// paneFrame is one pane: its title — the kinds it can show, the unit it
// shows, and split, maximise and close — over what it shows.
func (u *UI) paneFrame(gtx C, p *project, s shown, ps *panes, pn *pane, origin image.Point) D {
	key := paneKey(p, pn)
	size := gtx.Constraints.Max
	ps.rects[pn.id] = image.Rectangle{Min: origin, Max: origin.Add(size)}
	// A press anywhere in the pane focuses it, and still reaches what it
	// was on.
	for {
		e, ok := gtx.Event(pointer.Filter{Target: pn, Kinds: pointer.Press})
		if !ok {
			break
		}
		if e, ok := e.(pointer.Event); ok && e.Kind == pointer.Press {
			ps.focus = pn.id
		}
	}
	pass := pointer.PassOp{}.Push(gtx.Ops)
	area := clip.Rect{Max: size}.Push(gtx.Ops)
	event.Op(gtx.Ops, pn)
	area.Pop()
	pass.Pop()
	active := ps.focused() == pn || len(ps.root.leaves()) == 1
	control := func(name, mark string, act func()) W {
		btn := u.clicks.of(key + name)
		if u.clicked(gtx, btn) {
			act()
		}
		return func(gtx C) D {
			fg := u.p.Faint
			if btn.Hovered() {
				fg = u.p.Text
			}
			return u.pressable(gtx, btn, false, 4, inset(3, 3, u.icon(mark, 13, fg)))
		}
	}
	var kinds []W
	for _, k := range paneKinds {
		btn := u.clicks.of(key + "kind/" + string(k))
		if u.clicked(gtx, btn) {
			pn.kind = k
			ps.own()
		}
		if k == pn.kind {
			continue
		}
		kinds = append(kinds, func(gtx C) D {
			return u.pressable(gtx, btn, false, 4, inset(1, 5, u.text(sizeSmall, u.p.Faint, string(k))))
		})
	}
	// The controls are drawn marks, as a terminal of panes draws them:
	// split to the right, split below, maximise or restore, close.
	maxMark := "maximise"
	if ps.maxed == pn {
		maxMark = "restore"
	}
	controls := []W{
		control("right", "split-right", func() { ps.split(pn.id, layout.Horizontal) }),
		control("down", "split-down", func() { ps.split(pn.id, layout.Vertical) }),
		control("max", maxMark, func() { ps.maximise(pn.id) }),
	}
	if len(ps.root.leaves()) > 1 {
		controls = append(controls, control("close", "close", func() { ps.close(pn.id) }))
	}
	// The title says what the pane shows and of what; what else it could
	// show is offered while the pointer is on the title, as a terminal of
	// panes shows its pane headers on hover.
	hovered := pn.hover.Update(gtx.Source)
	what := []W{u.strong(sizeSmall, u.p.Text, string(pn.kind))}
	if pn.kind == paneAgent || pn.kind == paneDiff {
		if un := u.unitShown(s, pn); un != "" {
			what = append(what, u.mono(sizeSmall, u.p.Muted, un))
		}
	}
	what = append(what, u.oneLine(sizeSmall, u.p.Faint, "│ "+p.name))
	title := func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		d := inset(5, 10, func(gtx C) D {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			children := []layout.FlexChild{layout.Rigid(row(6, what...))}
			if hovered {
				children = append(children, layout.Rigid(layout.Spacer{Width: 10}.Layout), layout.Rigid(row(0, kinds...)))
			}
			children = append(children, layout.Flexed(1, fillAcross), layout.Rigid(row(1, controls...)))
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
		})(gtx)
		area := clip.Rect{Max: d.Size}.Push(gtx.Ops)
		pn.hover.Add(gtx.Ops)
		area.Pop()
		return d
	}
	body := func(gtx C) D { return u.paneBody(gtx, p, s, pn, key) }
	return u.paneCard(active, func(gtx C) D {
		gtx.Constraints.Min = gtx.Constraints.Max
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(title),
			layout.Flexed(1, body),
		)
	})(gtx)
}

// unitShown is the unit a unit's pane shows: the one chosen, or the one at
// work, or the last.
func (u *UI) unitShown(s shown, pn *pane) string {
	units := unitsOf(u, s)
	if len(units) == 0 {
		return ""
	}
	if slices.Contains(units, pn.unit) {
		return pn.unit
	}
	return unitAtWork(u, s, units)
}

// paneBody is what the pane shows.
func (u *UI) paneBody(gtx C, p *project, s shown, pn *pane, key string) D {
	switch pn.kind {
	case panePath:
		return u.taskView(gtx, p, s, true)
	case paneCosts:
		return u.statsPanel(p, s, true)(gtx)
	case paneChat:
		return u.turns(gtx, p)
	case paneSpec:
		rows := u.specBlock(p, s)
		l := u.lists.of(key + "list")
		return material.List(u.th, l).Layout(gtx, len(rows), func(gtx C, i int) D {
			return layout.Inset{Top: 8, Bottom: 2, Left: gutter, Right: gutter}.Layout(gtx, rows[i])
		})
	}
	units := unitsOf(u, s)
	if len(units) == 0 {
		return inset(pad, gutter, u.text(sizeSmall, u.p.Faint, "No unit has been carried yet: what each agent does and changes is shown here as it goes."))(gtx)
	}
	unit := pn.unit
	if !slices.Contains(units, unit) {
		unit = unitAtWork(u, s, units)
	}
	var chips []W
	for _, un := range units {
		btn := u.clicks.of(key + "unit/" + un)
		if u.clicked(gtx, btn) {
			pn.unit = un
			unit = un
		}
		chips = append(chips, func(gtx C) D {
			fg := u.p.Muted
			if un == unit {
				fg = u.p.Accent
			}
			return u.pressable(gtx, btn, un == unit, 4, inset(2, 6, u.mono(sizeSmall, fg, un)))
		})
	}
	var rows []W
	rows = append(rows, u.wrap(4, chips))
	switch pn.kind {
	case paneAgent:
		agent := s.v.Agent
		if len(agent) == 0 && s.c != nil {
			agent = u.tracesOf(s.c)
		}
		rows = append(rows, u.agentFeed(p, unit, agent[unit], forUnit(inArea(s.costs, 4), unit)))
	case paneDiff:
		rows = append(rows, u.diffOf(changeOf(p, s), unit)...)
	}
	l := u.lists.of(key + "list")
	return material.List(u.th, l).Layout(gtx, len(rows), func(gtx C, i int) D {
		return layout.Inset{Top: 6, Bottom: 2, Left: gutter, Right: gutter}.Layout(gtx, rows[i])
	})
}

// unitsOf is the units the task has carried or is carrying, in order.
func unitsOf(u *UI, s shown) []string {
	set := map[string]bool{}
	for un := range s.v.Agent {
		set[un] = true
	}
	if s.c != nil {
		for un := range u.tracesOf(s.c) {
			set[un] = true
		}
		for _, it := range s.c.Items {
			if it.Kind == "Candidate" && it.Field("Unit") != "" {
				set[it.Field("Unit")] = true
			}
		}
	}
	return sortedStrings(set)
}

// unitAtWork is the unit an agent is at work on, or the last one.
func unitAtWork(u *UI, s shown, units []string) string {
	for _, un := range units {
		events := s.v.Agent[un]
		if len(events) > 0 && events[len(events)-1].Kind != harness.Ended {
			return un
		}
	}
	return units[len(units)-1]
}

// changeOf is the change the task has on view, as its folder stands.
func changeOf(p *project, s shown) *workspace.Change {
	if s.c != nil {
		return s.c
	}
	return p.live
}

// diffOf is what the unit's candidate changed, file by file: the unified
// diff, lines added on green, removed on red, each hunk's place in accent.
func (u *UI) diffOf(c *workspace.Change, unit string) []W {
	if c == nil {
		return []W{u.text(sizeSmall, u.p.Faint, "Nothing is written yet.")}
	}
	cand := ""
	for _, it := range c.Items {
		if it.Kind == "Candidate" && it.Field("Unit") == unit {
			cand = it.ID
		}
	}
	if cand == "" {
		return []W{u.text(sizeSmall, u.p.Faint, unit+" has no candidate yet: what it changed is shown once it has one.")}
	}
	files := memo(u.docs, "diff|"+c.Change.Dir+"|"+cand, func() []protocol.FileDiff {
		d, _ := service.CandidateDiff(c.Change.Dir, cand)
		return d
	})
	if len(files) == 0 {
		return []W{u.text(sizeSmall, u.p.Faint, cand+" changed no file.")}
	}
	var out []W
	for _, f := range files {
		head := []W{u.mono(sizeSmall, u.p.Text, f.Path)}
		switch {
		case f.Unrecorded:
			head = append(head, u.text(sizeSmall, u.p.Faint, "how it stood before is not known"))
		default:
			if f.New {
				head = append(head, u.chip(u.p.OKSoft, u.p.OK, "new"))
			}
			head = append(head, u.mono(sizeSmall, u.p.OK, fmt.Sprintf("+%d", f.Added)), u.mono(sizeSmall, u.p.Fail, fmt.Sprintf("−%d", f.Removed)))
		}
		out = append(out, row(8, head...))
		var lines []W
		for _, l := range strings.Split(strings.TrimRight(f.Unified, "\n"), "\n") {
			if l == "" || strings.HasPrefix(l, "---") || strings.HasPrefix(l, "+++") {
				continue
			}
			lines = append(lines, u.diffLine(l))
		}
		if len(lines) > 0 {
			out = append(out, column(0, lines...))
		}
	}
	return out
}

// diffLine is one line of a unified diff, coloured by what it is, in the
// fixed-width face.
func (u *UI) diffLine(l string) W {
	bg, fg := u.diffColors(l)
	return func(gtx C) D {
		macro := op.Record(gtx.Ops)
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		dims := layout.Inset{Left: 6, Right: 6}.Layout(gtx, u.monoLine(sizeSmall, fg, strings.ReplaceAll(l, "\t", "    ")))
		call := macro.Stop()
		if bg.A > 0 {
			paint.FillShape(gtx.Ops, bg, clip.Rect{Max: dims.Size}.Op())
		}
		call.Add(gtx.Ops)
		return dims
	}
}

// diffColors is how a line of a unified diff is coloured: a hunk's place in
// accent, a line added on green, one removed on red, the rest plain.
func (u *UI) diffColors(l string) (bg, fg colorNRGBA) {
	// In colour alone, as a terminal draws a diff: no ground under a line.
	switch {
	case strings.HasPrefix(l, "@@"):
		return colorNRGBA{}, u.p.Accent
	case strings.HasPrefix(l, "+"):
		return colorNRGBA{}, u.p.OK
	case strings.HasPrefix(l, "-"):
		return colorNRGBA{}, u.p.Fail
	}
	return colorNRGBA{}, u.p.Text
}

// paneKey acts on the focused pane of the task on view, by the keys of a
// terminal of panes: ⌘D splits it right and ⇧⌘D below, ⇧⌘Enter maximises
// or restores it, ⌘W closes it, ⌘] and ⌘[ move to the next pane and the
// one before, ⌥⌘ and an arrow to the nearest that way. It reports whether
// the key was one of these, with a task on view.
func (u *UI) paneKey(e key.Event) bool {
	p := u.cur
	if p == nil || u.preferring || !inTask(p) {
		return false
	}
	ps := u.panesOf(p)
	id := ps.focused().id
	shift, alt := e.Modifiers.Contain(key.ModShift), e.Modifiers.Contain(key.ModAlt)
	switch {
	case alt && e.Name == key.NameLeftArrow:
		ps.toward(-1, 0)
	case alt && e.Name == key.NameRightArrow:
		ps.toward(1, 0)
	case alt && e.Name == key.NameUpArrow:
		ps.toward(0, -1)
	case alt && e.Name == key.NameDownArrow:
		ps.toward(0, 1)
	case alt:
		return false
	case e.Name == "D" && shift:
		ps.split(id, layout.Vertical)
		ps.focus = ps.nextID
	case e.Name == "D":
		ps.split(id, layout.Horizontal)
		ps.focus = ps.nextID
	case (e.Name == key.NameReturn || e.Name == key.NameEnter) && shift:
		ps.maximise(id)
	case e.Name == "W" && !shift:
		if len(ps.root.leaves()) > 1 {
			ps.close(id)
		} else {
			// The last pane closes the tab, as a terminal's last pane does.
			u.closeTab(tab{p.path, p.selected})
		}
	case e.Name == "]" && !shift:
		ps.cycle(1)
	case e.Name == "[" && !shift:
		ps.cycle(-1)
	default:
		return false
	}
	return true
}
