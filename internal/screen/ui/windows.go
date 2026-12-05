package ui

import (
	"fmt"
	"image"
	"slices"

	"gioui.org/gesture"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"

	"github.com/igannytskyi/iflow/internal/screen/workspace"
)

// A task is shown in windows, as a terminal of panes shows its sessions:
// over them the progress, its phases one line of steps; under it windows
// laid side by side, each titled with what it shows, each split, maximised
// or closed in place and divided by a boundary that is dragged. A phase's
// window lists what the phase produced; the work's window is what its
// agents did; an artifact clicked opens in a window of its own; the
// costs are a window too. A click on a step shows that phase in the
// phase's and the work's windows; until the person clicks one they follow
// the phase the task is in.

// winKind is what a window shows.
type winKind string

const (
	winProgress winKind = "Progress" // the phases, one line of steps, and what waits for the person
	winPhase    winKind = "Phase"    // what the phase produced, its artifacts
	winWork     winKind = "Work"     // what the phase's agents did
	winArtifact winKind = "Artifact" // one artifact, to read
	winCosts    winKind = "Costs"    // what the task has cost
	winChat     winKind = "Chat"     // the conversation about the task
)

// window is one leaf: what it shows, and for an artifact's which.
type window struct {
	id   int
	kind winKind
	item *workspace.Item
	// move is the window taken by its title to be laid elsewhere.
	move gesture.Drag
	// handed is, for an artifact's window, what an agent was handed, open
	// to read in place of an artifact: a path in the change's folder.
	handed string
}

// tile is a window, or two tiles divided side by side (Horizontal) or one
// over the other (Vertical), the first taking ratio of the room.
type tile struct {
	win   *window
	axis  layout.Axis
	ratio float32
	a, b  *tile
	// fit says the first is as tall as what it shows, not a share of the
	// room: the progress over the phase's windows.
	fit bool

	drag  gesture.Drag
	from  float32
	start float32
}

// windows is how one task's windows stand: the tiles, the window
// maximised over them, and the one last pressed.
type windows struct {
	root   *tile
	maxed  *window
	focus  int
	nextID int
	// later is what a click asked of the windows' layout — split, close,
	// open — done before the next frame lays them, never while one does.
	later []func()
	// rects is where each window was last laid, by its id, in the windows'
	// own frame; moving is the window being carried by its title, to where.
	rects  map[int]image.Rectangle
	laid   map[int]image.Rectangle // where they are laid in the frame being drawn
	moving int
	moveAt image.Point
}

// do asks for a change to the windows' layout, made before the next frame.
func (ws *windows) do(change func()) { ws.later = append(ws.later, change) }

func (ws *windows) leaf(kind winKind) *tile {
	ws.nextID++
	return &tile{win: &window{id: ws.nextID, kind: kind}}
}

// defaultWindows is a task's windows when first shown: the phase's
// artifacts beside its agents' work over the conversation, and the costs
// beside them all.
func defaultWindows() *windows {
	ws := &windows{}
	work := &tile{axis: layout.Vertical, ratio: 0.6, a: ws.leaf(winWork), b: ws.leaf(winChat)}
	phase := &tile{axis: layout.Horizontal, ratio: 0.32, a: ws.leaf(winPhase), b: work}
	// The progress is as tall as its line of steps, over the phase's
	// windows only; the costs stand beside all of them.
	left := &tile{axis: layout.Vertical, fit: true, ratio: 0.15, a: ws.leaf(winProgress), b: phase}
	ws.root = &tile{axis: layout.Horizontal, ratio: 0.8, a: left, b: ws.leaf(winCosts)}
	return ws
}

// find is the tile holding window id, and its parent.
func (t *tile) find(id int, parent *tile) (*tile, *tile) {
	if t.win != nil {
		if t.win.id == id {
			return t, parent
		}
		return nil, nil
	}
	if f, par := t.a.find(id, t); f != nil {
		return f, par
	}
	return t.b.find(id, t)
}

// leaves is every window, in reading order.
func (t *tile) leaves() []*window {
	if t.win != nil {
		return []*window{t.win}
	}
	return append(t.a.leaves(), t.b.leaves()...)
}

// split divides window id in two along axis, the new one after it showing
// the same.
func (ws *windows) split(id int, axis layout.Axis) {
	t, _ := ws.root.find(id, nil)
	if t == nil {
		return
	}
	old := &tile{win: t.win}
	next := ws.leaf(t.win.kind)
	if t.win.kind == winProgress {
		next.win.kind = winPhase // one progress is enough; its split is a phase
	}
	next.win.item = t.win.item
	t.win, t.axis, t.ratio, t.a, t.b = nil, axis, 0.5, old, next
	ws.maxed = nil
}

// close takes window id away, its neighbour taking its room; the last
// window stays.
func (ws *windows) close(id int) {
	t, parent := ws.root.find(id, nil)
	if t == nil || parent == nil {
		return
	}
	other := parent.a
	if other == t {
		other = parent.b
	}
	*parent = tile{win: other.win, axis: other.axis, ratio: other.ratio, a: other.a, b: other.b, fit: other.fit}
	if ws.maxed != nil && ws.maxed.id == id {
		ws.maxed = nil
	}
}

// maximise shows window id alone, or, maximised already, as it stood.
func (ws *windows) maximise(id int) {
	if ws.maxed != nil && ws.maxed.id == id {
		ws.maxed = nil
		return
	}
	if t, _ := ws.root.find(id, nil); t != nil {
		ws.maxed = t.win
	}
}

// openArtifact shows it in the artifact's window, opening one beside the
// work's window — or the phase's, or the last — where there is none.
func (ws *windows) openArtifact(it *workspace.Item) { ws.open(it, "") }

// openChat shows the conversation in a window of its own, beside the work,
// where none shows it.
func (ws *windows) openChat() {
	leaves := ws.root.leaves()
	if slices.ContainsFunc(leaves, func(w *window) bool { return w.kind == winChat }) {
		return
	}
	at := leaves[len(leaves)-1]
	if i := slices.IndexFunc(leaves, func(w *window) bool { return w.kind == winWork }); i >= 0 {
		at = leaves[i]
	}
	ws.split(at.id, layout.Horizontal)
	t, _ := ws.root.find(ws.nextID, nil)
	t.win.kind, t.win.item = winChat, nil
}

// side is where on a window another is laid down: beside it, or over or
// under it.
type side int

const (
	sideLeft side = iota
	sideRight
	sideTop
	sideBottom
)

// sideOf is the side of r nearest to pt.
func sideOf(r image.Rectangle, pt image.Point) side {
	fx := float32(pt.X-r.Min.X) / float32(max(r.Dx(), 1))
	fy := float32(pt.Y-r.Min.Y) / float32(max(r.Dy(), 1))
	d := map[side]float32{sideLeft: fx, sideRight: 1 - fx, sideTop: fy, sideBottom: 1 - fy}
	best := sideLeft
	for _, k := range []side{sideRight, sideTop, sideBottom} {
		if d[k] < d[best] {
			best = k
		}
	}
	return best
}

// half is the part of r a window laid on side would take.
func half(r image.Rectangle, sd side) image.Rectangle {
	switch sd {
	case sideLeft:
		r.Max.X = r.Min.X + r.Dx()/2
	case sideRight:
		r.Min.X = r.Max.X - r.Dx()/2
	case sideTop:
		r.Max.Y = r.Min.Y + r.Dy()/2
	default:
		r.Min.Y = r.Max.Y - r.Dy()/2
	}
	return r
}

// target is the window under pt other than the one moved, and the side of
// it pt is nearest.
func (ws *windows) target(pt image.Point) (int, side, bool) {
	for id, r := range ws.rects {
		if id != ws.moving && pt.In(r) {
			return id, sideOf(r, pt), true
		}
	}
	return 0, 0, false
}

// move takes window id from where it stands and lays it on side of window
// at: the neighbour it leaves takes its room, and at's room is divided
// between them.
func (ws *windows) move(id, at int, sd side) {
	if id == at {
		return
	}
	t, parent := ws.root.find(id, nil)
	if t == nil || parent == nil {
		return
	}
	w := t.win
	ws.close(id)
	target, _ := ws.root.find(at, nil)
	if target == nil {
		return
	}
	here := &tile{win: target.win}
	moved := &tile{win: w}
	axis := layout.Horizontal
	if sd == sideTop || sd == sideBottom {
		axis = layout.Vertical
	}
	a, b := here, moved
	if sd == sideLeft || sd == sideTop {
		a, b = moved, here
	}
	*target = tile{axis: axis, ratio: 0.5, a: a, b: b}
	ws.focus = id
}

// openHanded shows what an agent was handed in the artifact's window.
func (ws *windows) openHanded(path string) { ws.open(nil, path) }

func (ws *windows) open(it *workspace.Item, handed string) {
	leaves := ws.root.leaves()
	if i := slices.IndexFunc(leaves, func(w *window) bool { return w.kind == winArtifact }); i >= 0 {
		leaves[i].item, leaves[i].handed = it, handed
		ws.focus = leaves[i].id
		return
	}
	at := leaves[len(leaves)-1]
	for _, k := range []winKind{winWork, winPhase} {
		if i := slices.IndexFunc(leaves, func(w *window) bool { return w.kind == k }); i >= 0 {
			at = leaves[i]
			break
		}
	}
	ws.split(at.id, layout.Vertical)
	t, _ := ws.root.find(ws.nextID, nil)
	t.win.kind, t.win.item, t.win.handed = winArtifact, it, handed
	ws.focus = t.win.id
}

// windowsOf is the windows of the task p has on view.
func (u *UI) windowsOf(p *project) *windows {
	if p.windows == nil {
		p.windows = map[string]*windows{}
	}
	ws, ok := p.windows[p.selected]
	if !ok {
		ws = defaultWindows()
		p.windows[p.selected] = ws
	}
	return ws
}

// taskWindows lays the task's windows out, as cards on the window's ground.
func (u *UI) taskWindows(gtx C, p *project, s shown) D {
	ws := u.windowsOf(p)
	for _, change := range ws.later {
		change()
	}
	ws.later = nil
	// What was asked to be opened elsewhere — an object named in another,
	// what an agent was handed — opens in the artifact's window; a
	// specification waiting for the person opens there once each question.
	if p.item != nil {
		ws.openArtifact(p.item)
		p.item = nil
	}
	if p.handedView != "" {
		ws.openHanded(p.handedView)
		p.handedView = ""
	}
	// What a question asks the person to read opens with it, once: the
	// specification, or, for the finished change, the whole of its diff.
	if q := s.v.Question; s.live && q != "" && p.openedFor != q {
		p.openedFor = q
		kind := "Specification"
		if assuring(s) {
			kind = "Diff"
		}
		if it := itemOf(s.c, kind); it != nil {
			ws.openArtifact(it)
		}
	}
	// A window let go looks for where to be laid among the windows as the
	// last frame laid them all: this frame has not laid them all yet.
	ws.laid = map[int]image.Rectangle{}
	defer func() { ws.rects = ws.laid }()
	var d D
	if ws.maxed != nil {
		d = u.winFrame(gtx, p, s, ws, ws.maxed, image.Point{})
	} else {
		d = u.tileLayout(gtx, p, s, ws, ws.root, image.Point{})
	}
	// A window carried by its title shows where it would be laid: the
	// half of the window under the pointer it would take.
	if ws.moving != 0 {
		if at, sd, ok := ws.target(ws.moveAt); ok {
			r := half(ws.rects[at], sd)
			tint := u.p.Accent
			tint.A = 0x38
			paint.FillShape(gtx.Ops, tint, clip.UniformRRect(r, gtx.Dp(cardRadius)).Op(gtx.Ops))
		}
	}
	return d
}

// tileLayout lays t out in the room it is given, at origin in the
// windows' own frame.
func (u *UI) tileLayout(gtx C, p *project, s shown, ws *windows, t *tile, origin image.Point) D {
	if t.win != nil {
		return u.winFrame(gtx, p, s, ws, t.win, origin)
	}
	horizontal := t.axis == layout.Horizontal
	axis := gesture.Vertical
	if horizontal {
		axis = gesture.Horizontal
	}
	total := gtx.Constraints.Max.Y
	if horizontal {
		total = gtx.Constraints.Max.X
	}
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
				t.ratio = min(max(t.start+(pos-t.from)/float32(total), 0.12), 0.88)
			}
		}
	}
	h := gtx.Dp(paneGap)
	first := int(float32(total-h) * t.ratio)
	if t.fit && !horizontal && t.a.win != nil && t.a.win.kind == winProgress {
		first = min(u.fitHeight(gtx, p, s), total-h)
	}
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
	u.tileLayout(ag, p, s, ws, t.a, origin)

	// The boundary is the ground between two cards, taken hold of to size
	// them.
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
	if t.drag.Dragging() {
		paint.FillShape(gtx.Ops, u.p.Muted, clip.Rect(bar).Op())
	}
	st.Pop()

	st = op.Offset(offset(first + h)).Push(gtx.Ops)
	bg := gtx
	bg.Constraints = layout.Exact(size(second))
	u.tileLayout(bg, p, s, ws, t.b, origin.Add(offset(first+h)))
	st.Pop()
	return D{Size: gtx.Constraints.Max}
}

// winKey is the prefix of the names of a window's controls.
func winKey(p *project, w *window) string {
	return fmt.Sprintf("win/%s/%s/%d/", p.path, p.selected, w.id)
}

// winFrame is one window: its title — what it shows, and split, maximise
// and close — over what it shows.
func (u *UI) winFrame(gtx C, p *project, s shown, ws *windows, w *window, origin image.Point) D {
	key := winKey(p, w)
	size := gtx.Constraints.Max
	ws.laid[w.id] = image.Rectangle{Min: origin, Max: origin.Add(size)}
	// Taken by its title, the window is carried to where it is let go: laid
	// on the side of the window there that the pointer is nearest.
	for {
		e, ok := w.move.Update(gtx.Metric, gtx.Source, gesture.Both)
		if !ok {
			break
		}
		at := origin.Add(image.Pt(int(e.Position.X), int(e.Position.Y)))
		switch e.Kind {
		case pointer.Press:
			ws.moving, ws.moveAt = w.id, at
		case pointer.Drag:
			ws.moveAt = at
			u.invalidate()
		case pointer.Release:
			if target, sd, ok := ws.target(at); ok && ws.moving == w.id {
				id := w.id
				ws.do(func() { ws.move(id, target, sd) })
			}
			ws.moving = 0
			u.acted = true
		case pointer.Cancel:
			ws.moving = 0
		}
	}
	// A press anywhere in the window makes it the one last pressed, and
	// still reaches what it was on.
	for {
		e, ok := gtx.Event(pointer.Filter{Target: w, Kinds: pointer.Press})
		if !ok {
			break
		}
		if e, ok := e.(pointer.Event); ok && e.Kind == pointer.Press {
			ws.focus = w.id
		}
	}
	pass := pointer.PassOp{}.Push(gtx.Ops)
	area := clip.Rect{Max: size}.Push(gtx.Ops)
	event.Op(gtx.Ops, w)
	area.Pop()
	pass.Pop()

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
	maxMark := "maximise"
	if ws.maxed == w {
		maxMark = "restore"
	}
	var controls []W
	if w.kind == winProgress {
		// What is done to the task stands with how it goes, apart from
		// what is done to the window.
		if task := u.taskControls(gtx, p, s); len(task) > 0 {
			controls = append(task, rule(u.p.Line))
		}
	}
	controls = append(controls,
		control("right", "split-right", func() { ws.do(func() { ws.split(w.id, layout.Horizontal) }) }),
		control("down", "split-down", func() { ws.do(func() { ws.split(w.id, layout.Vertical) }) }),
		control("max", maxMark, func() { ws.do(func() { ws.maximise(w.id) }) }),
	)
	// The progress and the conversation stay: one is how the task is read,
	// the other where the person speaks to it.
	if len(ws.root.leaves()) > 1 && w.kind != winChat && w.kind != winProgress {
		controls = append(controls, control("close", "close", func() { ws.do(func() { ws.close(w.id) }) }))
	}
	title := func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		// The title is laid first and its handle put under it: what the
		// title holds that is pressed — a step, a control — takes the press,
		// and the rest of the title carries the window.
		macro := op.Record(gtx.Ops)
		d := inset(5, 10, func(gtx C) D {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, u.winTitle(p, s, w)),
				layout.Rigid(row(1, controls...)))
		})(gtx)
		call := macro.Stop()
		if len(ws.root.leaves()) > 1 && ws.maxed == nil {
			area := clip.Rect{Max: d.Size}.Push(gtx.Ops)
			pointer.CursorGrab.Add(gtx.Ops)
			w.move.Add(gtx.Ops)
			area.Pop()
		}
		call.Add(gtx.Ops)
		return d
	}
	active := ws.focus == w.id
	return u.paneCard(active, func(gtx C) D {
		gtx.Constraints.Min = gtx.Constraints.Max
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(title),
			layout.Flexed(1, func(gtx C) D { return u.winBody(gtx, p, s, ws, w) }))
	})(gtx)
}

// winTitle is what a window shows, said in its title.
func (u *UI) winTitle(p *project, s shown, w *window) W {
	n := u.phaseOf(p, s)
	phase := fmt.Sprintf("%02d %s", n, u.model.Area(n).Name)
	switch w.kind {
	case winProgress:
		// The steps are the progress's title: the window is one line, and
		// grows only by what the task waits on the person for.
		return u.stepper(p, s)
	case winPhase:
		return row(6, u.strong(sizeSmall, u.p.Text, phase), u.oneLine(sizeSmall, u.p.Faint, "│ what it produced"))
	case winWork:
		return row(6, u.strong(sizeSmall, u.p.Text, "Work"), u.oneLine(sizeSmall, u.p.Faint, "│ "+phase))
	case winArtifact:
		if w.handed != "" {
			return row(6, u.strong(sizeSmall, u.p.Text, "Handed"), u.oneLine(sizeSmall, u.p.Faint, "│ "+w.handed))
		}
		if w.item != nil {
			return row(6, u.strong(sizeSmall, u.p.Text, w.item.ID), u.oneLine(sizeSmall, u.p.Faint, "│ "+kindName(w.item.Kind)))
		}
	}
	return u.strong(sizeSmall, u.p.Text, string(w.kind))
}

// winBody is what a window shows.
func (u *UI) winBody(gtx C, p *project, s shown, ws *windows, w *window) D {
	n := u.phaseOf(p, s)
	switch w.kind {
	case winProgress:
		// While the task waits on the person, what it waits for stands under
		// its steps.
		// So does closing it, while the person writes why, and what
		// refused what they did.
		var parts []W
		if s.live && s.v.Question != "" {
			parts = append(parts, u.waitingBar(p, s))
		}
		if c := s.c; c != nil && p.closing == c.Change.Dir {
			parts = append(parts, u.closeForm(p, c))
		}
		if p.resolveErr != "" {
			parts = append(parts, u.text(sizeSmall, u.p.Fail, p.resolveErr))
		}
		return inset(0, 10, column(8, parts...))(gtx)
	case winPhase:
		return u.artifacts(p, s, n, ws)(gtx)
	case winWork:
		if n == 4 {
			return u.execution(p, s)(gtx)
		}
		return u.rows(winKey(p, w)+"list", u.work(p, s, n))(gtx)
	case winArtifact:
		switch {
		case w.handed != "" && s.c != nil:
			return u.rows(winKey(p, w)+"list", u.handedRows(s, w.handed))(gtx)
		case w.item == nil:
			return inset(pad, gutter, u.text(sizeSmall, u.p.Faint, "Click an artifact to read it here."))(gtx)
		}
		return u.rows(winKey(p, w)+"list", u.artifactView(p, s, w.item))(gtx)
	case winCosts:
		return u.rows(winKey(p, w)+"list", u.costRows(p, s))(gtx)
	case winChat:
		// The conversation over the box the person writes in: to ask, to
		// run, or, while the task waits, to say what to change.
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Flexed(1, func(gtx C) D { return u.turns(gtx, p) }),
			layout.Rigid(inset(8, 10, u.composer(p))))
	}
	return D{}
}

// fitHeight is how tall the progress is, fitted to what it shows: its line
// of steps, and under it what the task waits on the person for, the closing
// they write, and what refused what they did.
func (u *UI) fitHeight(gtx C, p *project, s shown) int {
	h := gtx.Dp(36)
	// What it asks to have judged is measured at the window's width, as
	// many lines as it takes.
	body := gtx
	body.Constraints = layout.Constraints{Max: image.Pt(max(0, gtx.Constraints.Max.X-gtx.Dp(22)), gtx.Constraints.Max.Y)}
	if s.live && s.v.Question != "" {
		h += gtx.Dp(36)
		for _, w := range u.judged(s) {
			h += recordOp(body, w).dims.Size.Y + gtx.Dp(6) // measured, never drawn
		}
	}
	if c := s.c; c != nil && p.closing == c.Change.Dir {
		h += gtx.Dp(44)
		if len(supersedersOf(p, c)) > 0 {
			h += gtx.Dp(34)
		}
	}
	if p.resolveErr != "" {
		h += gtx.Dp(26)
	}
	return h
}
