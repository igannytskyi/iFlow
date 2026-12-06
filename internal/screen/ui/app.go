package ui

import (
	"context"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gioui.org/app"
	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/igannytskyi/iflow/internal/method"
	"github.com/igannytskyi/iflow/internal/screen/notify"
	"github.com/igannytskyi/iflow/internal/screen/workspace"
	"github.com/igannytskyi/iflow/internal/service"
	"github.com/igannytskyi/iflow/internal/service/protocol"
	"github.com/igannytskyi/iflow/internal/tuning"
)

// UI is the whole interface and everything it remembers between frames.
type UI struct {
	win      *app.Window
	ctx      context.Context
	parallel int
	th       *material.Theme
	p        palette
	dark     bool
	model    *method.Model

	// sites are the services the window speaks to, this machine's first,
	// each with its projects; routes says which one each project's folder
	// is read at.
	sites  []*site
	routes routes
	// runOf is the project each run the window holds belongs to, so that
	// what the service tells of a run reaches its project: told from the
	// client's goroutine, it is guarded.
	runsMu sync.Mutex
	// told is what the person was last told of each run, by the system's
	// notification, while the window was not the one they looked at;
	// focused says whether it is, written by the window's loop and read on
	// the client's goroutine.
	told    service.Teller
	focused atomic.Bool
	post    func(ctx context.Context, title, body, run string) error // the system's notification, about a run
	runOf   map[runRef]*project
	// openList is the role whose model list is open in the Settings, "" for
	// none, so that at most one list is drawn in a frame.
	openList   string
	settings   *settings
	projects   []*project
	cur        *project
	preferring bool // the settings are open in place of a project
	// activity is the sidebar showing every task of every project by how
	// much it needs the person, in place of the projects.
	activity bool
	// commands is the palette of what the window can do, opened over it.
	commands commands
	// focusTask is the box of the current project's next task to be
	// focused when the frame is drawn, as a command asked.
	focusTask bool

	adding widget.Editor // a project's path, typed when no folder chooser can be called
	// addingTo is the service the path field adds a project to, nil while
	// the field is not shown; focusPath asks the frame to give the field
	// the keyboard, as it opens.
	addingTo  *site
	focusPath bool
	chosen    chan chosen // what the system's folder chooser answered
	tabs      []tab       // the tasks open, in the order they were opened
	badge     int         // what the Dock badge says: how many tasks wait for the person

	clicks clicks
	// acted is set when anything a person did this frame changed what is to
	// be drawn: the frame that follows is asked for at once, not left to the
	// next event that happens to come.
	acted  bool
	lists  lists
	docs   *docs
	splits map[string]*split
}

// Options says what to show and what to work with.
type Options struct {
	Model *method.Model
	// Parallel is how many changes the gate is asked about at once.
	Parallel int
	// Projects are opened beside those the workbench remembers, at this
	// machine's service; the first named is the one shown.
	Projects []string
	// Examples are opened when no project is named and none is remembered,
	// so that a first start has something to show.
	Examples []string
	// Services are those the window speaks to, each with its projects,
	// shown in this order: this machine's first, where it is one of them.
	Services []Service
}

func newUI(ctx context.Context, o Options, s *settings) *UI {
	u := &UI{model: o.Model, settings: s, ctx: ctx, parallel: max(o.Parallel, 1),
		clicks: clicks{}, lists: lists{}, splits: map[string]*split{}}
	u.docs = newDocs(routed{&u.routes})
	u.adding.SingleLine, u.adding.Submit = true, true
	u.post = func(ctx context.Context, title, body, _ string) error {
		ctx, cancel := context.WithTimeout(ctx, u.bounds().Screen.Notice.D())
		defer cancel()
		return notify.Send(ctx, title, body)
	}
	if native := nativeNotices(); native != nil {
		u.post = native // run as the app: its notifications are its own, and open it
	}
	services := o.Services
	if len(services) == 0 {
		// Nothing to speak to: the window shows this machine's projects, and
		// says why nothing can be run.
		services = []Service{{Name: "this Mac"}}
	}
	for _, o := range services {
		t := newSite(o)
		u.sites = append(u.sites, t)
		if o.Connect == nil {
			continue
		}
		if c, err := o.Connect(func(run string) { u.moved(t, run) }); err != nil {
			t.why.Store(new(err.Error()))
		} else {
			t.connected(c)
			u.askChoice(t)
			go u.overhear(t, c)
		}
	}
	u.chosen = make(chan chosen, 1)
	u.setTheme(s.Dark)
	if here := u.local(); here != nil {
		u.openLocal(here, o, s)
	}
	for _, t := range u.sites {
		if t.remote() {
			u.openRemote(t, s)
		}
	}
	s.save()
	u.restoreTabs()
	return u
}

// openLocal opens the projects of this machine's service: those named,
// those remembered, or the examples on a first start.
func (u *UI) openLocal(here *site, o Options, s *settings) {
	named := o.Projects
	if len(named) == 0 && len(s.Projects) == 0 {
		named = o.Examples
	}
	for _, p := range named {
		if abs, err := filepath.Abs(p); err == nil {
			s.add(abs)
		}
	}
	open := s.Open
	if len(o.Projects) > 0 {
		open, _ = filepath.Abs(o.Projects[0])
	}
	for _, path := range s.Projects {
		p := u.place(newProject(here, path))
		u.load(p)
		if path == open || u.cur == nil {
			u.cur = p
		}
	}
}

// local is this machine's service, nil where the window speaks to none.
func (u *UI) local() *site {
	for _, t := range u.sites {
		if !t.remote() {
			return t
		}
	}
	return nil
}

// here is the service whose choice of models the settings show and whose
// tuning the window follows: this machine's, or the first.
func (u *UI) here() *site {
	if t := u.local(); t != nil {
		return t
	}
	if len(u.sites) > 0 {
		return u.sites[0]
	}
	return nil
}

// place puts p among the projects after the last of its service's, so
// that the list runs service by service, as the sidebar shows it, and
// says its folder is read at that service.
func (u *UI) place(p *project) *project {
	order := slices.Index(u.sites, p.site)
	i := len(u.projects)
	for j, q := range u.projects {
		if slices.Index(u.sites, q.site) > order {
			i = j
			break
		}
	}
	u.projects = slices.Insert(u.projects, i, p)
	u.routes.set(p.path, p.site)
	return p
}

// unplace takes p off the projects.
func (u *UI) unplace(p *project) {
	u.projects = slices.DeleteFunc(u.projects, func(q *project) bool { return q == p })
	u.routes.set(p.path, nil)
}

// projectAt is the window's project at path, at any service, or nil.
func (u *UI) projectAt(path string) *project {
	if i := slices.IndexFunc(u.projects, func(p *project) bool { return p.path == path }); i >= 0 {
		return u.projects[i]
	}
	return nil
}

// Run opens the window and returns when it is closed.
func Run(ctx context.Context, o Options) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	u := newUI(ctx, o, loadSettings())
	u.win = new(app.Window)
	u.win.Option(app.Title("iFlow"), app.Size(unit.Dp(1440), unit.Dp(900)), app.MinSize(unit.Dp(1000), unit.Dp(620)))
	go showIcon()
	// A signal to stop closes the window, which ends the loop below.
	go func() {
		<-ctx.Done()
		u.win.Perform(system.ActionClose)
	}()
	var ops op.Ops
	for {
		switch e := u.win.Event().(type) {
		case app.DestroyEvent:
			return e.Err
		case app.ConfigEvent:
			u.focused.Store(e.Config.Focused)
		case app.FrameEvent:
			gtx := app.NewContext(&ops, e)
			u.frame(gtx)
			e.Frame(gtx.Ops)
		}
	}
}

// intake starts reading again every project that went stale and takes in
// what was read, and reports whether any task is running.
func (u *UI) intake() (running bool) {
	u.takeRedialed()
	// A notification clicked opens the task it was about.
	select {
	case run := <-noticesOpened:
		var p *project
		u.runsMu.Lock()
		for r, q := range u.runOf {
			if r.String() == run {
				p = q
			}
		}
		u.runsMu.Unlock()
		if p != nil {
			u.showIn(p, runKey, p.live)
		}
	default:
	}
	u.takeCarried()
	u.takeAdded()
	for _, p := range u.projects {
		if p.stale.Swap(false) {
			u.reload(p)
		}
		if l := p.pending.Swap(nil); l != nil {
			u.take(p, l)
		}
		running = running || p.running()
	}
	return running
}

// frame draws one frame. While any task runs, the next frame is asked for a
// second later, so that clocks move even when nothing else does.
func (u *UI) frame(gtx C) {
	u.keys(gtx)
	// The Dock says how many tasks wait for the person, as it changes.
	if n := u.waiting(); n != u.badge && u.win != nil {
		u.badge = n
		go showBadge(n)
	}
	if u.intake() {
		gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(time.Second)})
	}
	if u.cur != nil && u.cur.ws != nil {
		u.cur.ws.RLock()
		defer u.cur.ws.RUnlock()
	}
	u.layout(gtx)
	if u.focusTask && u.cur != nil {
		u.focusTask = false
		gtx.Execute(key.FocusCmd{Tag: &u.cur.task})
	}
	if u.acted {
		u.acted = false
		u.keepLayout()
		gtx.Execute(op.InvalidateCmd{})
	}
}

// clicked reports a click on btn, and that the frame is to be drawn again.
func (u *UI) clicked(gtx C, btn *widget.Clickable) bool {
	if btn.Clicked(gtx) {
		u.acted = true
		return true
	}
	return false
}

func (u *UI) setTheme(dark bool) {
	u.dark = dark
	u.p = lightPalette
	if dark {
		u.p = darkPalette
	}
	u.th = newTheme(u.p)
}

// shortcut is the whole keyboard contract of the workbench in one
// dispatcher, free of input, output, rendering and logging: it answers for
// the keys the workbench claims — the platform shortcut modifier with N,
// with the digits 1 to 9, with a full stop for the Activity, and with Shift
// and P for the commands; Control with Tab; and Escape — and reports whether it handled the
// key. When it returns false, whatever handling follows applies unchanged.
func (u *UI) shortcut(e key.Event) bool {
	if e.State != key.Press {
		return false // a key let go is never a shortcut
	}
	switch {
	// Escape is judged on its name alone: whatever modifiers ride along,
	// it still closes what was opened last, one layer per press.
	case e.Name == key.NameEscape:
		if u.commands.open {
			u.commands.open = false
			return true
		}
		if u.addingTo != nil {
			u.addingTo = nil
			u.adding.SetText("")
			return true
		}
		if u.cur == nil {
			return false
		}
		if u.cur.closeTop() {
			return true
		}
		if u.preferring {
			u.preferring = false
			u.openList = ""
			return true
		}
		return false
	case e.Modifiers.Contain(key.ModCtrl) && e.Name == key.NameTab:
		// The tabs, one after another, as a terminal's: Shift goes back.
		return u.nextTab(map[bool]int{true: -1, false: 1}[e.Modifiers.Contain(key.ModShift)])
	case e.Modifiers.Contain(key.ModShortcut) && e.Modifiers.Contain(key.ModShift) && e.Name == "P":
		u.openCommands()
		return true
	case e.Modifiers.Contain(key.ModShortcut):
		switch e.Name {
		case ".":
			u.activity = !u.activity
			return true
		case "N":
			if u.cur == nil {
				return false
			}
			u.cur.selected = newKey
			return true
		case "1", "2", "3", "4", "5", "6", "7", "8", "9":
			n := int(e.Name[0] - '0')
			if n > len(u.projects) {
				return false
			}
			// The same sequence a project row in the sidebar runs: make
			// the project current, then clear what it has on view. Its
			// handover view is left exactly as it was, whether the project
			// was current already or not.
			chosen := u.projects[n-1]
			u.select_(chosen)
			chosen.selected, chosen.item, chosen.foundation = "", nil, 0
			return true
		}
	}
	return false
}

// shortcutKeys are the keys the workbench claims, each named: a filter with
// no name matches only keys pressed without modifiers, so Cmd+N would never
// arrive through one.
var shortcutKeys = func() []event.Filter {
	fs := []event.Filter{
		key.Filter{Name: key.NameEscape, Optional: key.ModShift | key.ModCtrl | key.ModAlt | key.ModCommand | key.ModSuper},
		key.Filter{Name: "N", Required: key.ModShortcut},
		key.Filter{Name: "P", Required: key.ModShortcut | key.ModShift},
		key.Filter{Name: ".", Required: key.ModShortcut},
	}
	for d := '1'; d <= '9'; d++ {
		fs = append(fs, key.Filter{Name: key.Name(string(d)), Required: key.ModShortcut})
	}
	// The tabs', as a terminal of tabs has them.
	fs = append(fs, key.Filter{Name: key.NameTab, Required: key.ModCtrl, Optional: key.ModShift})
	return fs
}()

// keys: the shortcut dispatcher speaks first for the keys the workbench
// claims; Escape closes what was opened last.
func (u *UI) keys(gtx C) {
	for {
		ev, ok := gtx.Event(shortcutKeys...)
		if !ok {
			return
		}
		e, ok := ev.(key.Event)
		if !ok {
			continue
		}
		if u.shortcut(e) {
			u.acted = true
			if e.Name == "N" && u.cur != nil {
				gtx.Execute(key.FocusCmd{Tag: &u.cur.task})
			}
			continue
		}
		if e.State == key.Press && u.cur != nil && e.Name == key.NameEscape {
			u.acted = true
			u.cur.item = nil
		}
	}
}

func (u *UI) layout(gtx C) D {
	// The ground under everything, as a terminal of panes lays its panes
	// on the desktop's tint: a soft fall from one colour to another.
	paint.LinearGradientOp{Stop1: f32.Pt(0, 0), Color1: u.p.BgTop,
		Stop2: f32.Pt(0, float32(gtx.Constraints.Max.Y)), Color2: u.p.BgBottom}.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	d := u.splitOf("projects", 230, 180, 420).layout(gtx, u, u.sidebar, u.main, false)
	u.palette(gtx)
	return d
}

// sidebar is every project and how each stands, under the service it is
// at, a way to add one to each, and the way to the settings.
func (u *UI) sidebar(gtx C) D {
	select {
	case c := <-u.chosen:
		if c.unavailable {
			u.addingTo, u.focusPath = u.local(), true
		} else {
			u.addProject(c.path)
		}
	default:
	}
	for {
		e, ok := u.adding.Update(gtx)
		if !ok {
			break
		}
		if s, ok := e.(widget.SubmitEvent); ok && u.addingTo != nil {
			u.acted = true
			if u.addingTo.remote() {
				u.addRemote(u.addingTo, s.Text)
			} else {
				u.addProject(s.Text)
			}
		}
	}
	prefs := u.clicks.of("settings")
	if u.clicked(gtx, prefs) {
		u.preferring = !u.preferring
	}
	var rows []W
	if u.activity {
		rows = u.activityRows()
	}
	// First what waits for the person, in every project: seen at once,
	// opened at the phase that asks.
	if waits := u.waitingRows(); len(waits) > 0 && !u.activity {
		rows = append(rows, inset(4, 8, u.strong(sizeSmall, u.p.Note, "Waiting for you")))
		rows = append(rows, waits...)
		rows = append(rows, layout.Spacer{Height: 10}.Layout)
	}
	for i, t := range u.sites {
		if u.activity {
			break
		}
		if i > 0 {
			rows = append(rows, layout.Spacer{Height: 10}.Layout)
		}
		rows = append(rows, u.siteRow(t))
		if u.addingTo == t {
			rows = append(rows, u.pathField(t))
		}
		for _, p := range u.projects {
			if p.site != t {
				continue
			}
			rows = append(rows, u.projectRow(p))
			if p == u.cur && !u.preferring {
				rows = append(rows, u.taskRows(p)...)
			}
		}
	}
	l := u.lists.of("projects")
	if u.activity {
		l = u.lists.of("activity")
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		// The window's name is its own title; the sidebar is the projects,
		// as a terminal's is its sessions.
		layout.Rigid(inset(10, 10, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(u.segmented(
					u.choice("sidebar/projects", "Projects", !u.activity, func() { u.activity = false }),
					u.choice("sidebar/activity", "Activity", u.activity, func() { u.activity = true }))),
				layout.Flexed(1, nothing),
			)
		})),
		layout.Flexed(1, func(gtx C) D {
			return material.List(u.th, l).Layout(gtx, len(rows), func(gtx C, i int) D {
				return layout.Inset{Left: 6, Right: 6, Bottom: 1}.Layout(gtx, rows[i])
			})
		}),
		layout.Rigid(inset(8, 6, func(gtx C) D {
			return u.pressable(gtx, prefs, u.preferring, 6, stretch(inset(5, 8, u.text(sizeSmall, u.p.Muted, "Settings"))))
		})),
	)
}

// siteRow heads a service's projects: its name, whether the window speaks
// to it — and why not, where it does not — and a way to add a project to
// it.
func (u *UI) siteRow(t *site) W {
	return func(gtx C) D {
		plus := u.clicks.of("site/add/" + t.Name)
		if u.clicked(gtx, plus) {
			u.choose(t)
		}
		state, why := u.p.OK, ""
		if t.client() == nil {
			state, why = u.p.Fail, *t.why.Load()
		}
		head := func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(8)}.Layout(gtx,
				layout.Rigid(dot(state, 6)),
				layout.Flexed(1, u.oneLine(sizeSmall, u.p.Muted, strings.ToUpper(t.Name))),
				layout.Rigid(func(gtx C) D {
					return u.pressable(gtx, plus, u.addingTo == t, 6, inset(0, 7, u.strong(sizeBody, u.p.Muted, "+")))
				}),
			)
		}
		if why == "" {
			return inset(4, 8, head)(gtx)
		}
		return inset(4, 8, column(2, head, u.text(sizeSmall, u.p.Fail, why)))(gtx)
	}
}

// pathField is where a project's path is typed, for the service t: a
// folder of this machine's where no folder chooser can be called, or one
// of the server's, or a repository's URL, which the server clones.
func (u *UI) pathField(t *site) W {
	return inset(4, pad, func(gtx C) D {
		if u.focusPath {
			u.focusPath = false
			gtx.Execute(key.FocusCmd{Tag: &u.adding})
		}
		hint := "a project's folder"
		if t.remote() {
			hint = "a folder there, or a repository's URL"
		}
		field := box(u.p.Bg, u.p.Accent, 6, 8, func(gtx C) D {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			ed := material.Editor(u.th, &u.adding, hint)
			ed.TextSize = sizeSmall
			return ed.Layout(gtx)
		})
		parts := []W{field, inset(0, 2, u.text(sizeSmall, u.p.Faint, "Enter adds it · Esc or + again closes"))}
		if t.addFail != "" {
			parts = append(parts, u.text(sizeSmall, u.p.Fail, t.addFail))
		}
		return column(4, parts...)(gtx)
	})
}

// choose asks the system for a folder to add to this machine's service;
// where it cannot, or the service is a server's, whose folders are not
// this machine's, a path field opens instead. Asked again, it closes.
func (u *UI) choose(t *site) {
	if u.addingTo == t {
		u.addingTo = nil
		return
	}
	if t.remote() {
		u.addingTo, t.addFail, u.focusPath = t, "", true
		return
	}
	go func() {
		path, err := pickFolder(u.ctx, "Choose the folder of a project")
		if err != nil || path != "" {
			u.chosen <- chosen{path: path, unavailable: err != nil}
			u.invalidate()
		}
	}()
}

// chosen is what the folder chooser answered: a folder, or that there is no
// chooser to ask.
type chosen struct {
	path        string
	unavailable bool
}

// addProject adds a folder of this machine's to its service's projects.
func (u *UI) addProject(path string) {
	here := u.local()
	path = strings.TrimSpace(path)
	if strings.HasPrefix(path, "~/") {
		if h, err := os.UserHomeDir(); err == nil {
			path = filepath.Join(h, path[2:])
		}
	}
	abs, err := filepath.Abs(path)
	if here == nil || path == "" || err != nil {
		return
	}
	if st, err := os.Stat(abs); err != nil || !st.IsDir() {
		return
	}
	u.adding.SetText("")
	u.addingTo = nil
	if p := u.projectAt(abs); p != nil {
		// A folder is one project's: one of a server's with the same path
		// is not this one, and this one is not added beside it.
		if p.site == here {
			u.select_(p)
		}
		return
	}
	p := u.place(newProject(here, abs))
	u.load(p)
	u.settings.add(abs)
	u.select_(p)
}

func (u *UI) select_(p *project) {
	u.cur, u.preferring = p, false
	u.settings.Open = p.path
	u.settings.save()
}

// stateColor is the colour a project's state is shown in.
func (u *UI) stateColor(s string) colorNRGBA {
	switch s {
	case "working":
		return u.p.Accent
	case "waiting for you":
		return u.p.Note
	case "stopped":
		return u.p.Fail
	case "landed":
		return u.p.OK
	case "closed":
		return u.p.Muted
	}
	return u.p.Faint
}

func (u *UI) projectRow(p *project) W {
	return func(gtx C) D {
		btn := u.clicks.of("project/" + p.path)
		if u.clicked(gtx, btn) {
			u.select_(p)
			p.selected, p.item, p.foundation = "", nil, 0
		}
		state := p.state()
		line := state
		if v, ok := p.view(); ok {
			if !v.Spent.Zero() {
				line += " · " + money(v.Spent.CostUSD)
			}
			if !v.Finished && len(v.Steps) > 0 {
				line += " · " + elapsed(time.Since(v.Steps[0].At).Milliseconds())
			}
		} else if p.ws != nil {
			line = plural(len(p.ws.Changes), "task")
		}
		return u.pressable(gtx, btn, u.cur == p && !u.preferring, 6, stretch(inset(5, 8, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle, Gap: gtx.Dp(8)}.Layout(gtx,
				layout.Rigid(dot(u.stateColor(state), 7)),
				layout.Flexed(1, u.oneLine(sizeBody, u.p.Text, p.name)),
				layout.Rigid(u.oneLine(sizeSmall, u.p.Faint, line)),
			)
		})))
	}
}

// taskRows are what a project offers under its name: a new intent, the
// tasks still active — running, waiting, stopped — and, folded away until
// asked for, those that landed.
func (u *UI) taskRows(p *project) []W {
	out := []W{u.newIntentRow(p)}
	var done []W
	for _, e := range u.entriesOf(p) {
		row := u.taskRow(p, e.key, e.title, e.state, e.c)
		if e.state == "landed" || e.state == "closed" {
			done = append(done, row)
		} else {
			out = append(out, row)
		}
	}
	if len(done) > 0 {
		out = append(out, u.foldRow(p, len(done)))
		if p.showDone || u.settings.ShowLanded {
			out = append(out, done...)
		}
	}
	return out
}

func (u *UI) newIntentRow(p *project) W {
	return func(gtx C) D {
		btn := u.clicks.of("task/new/" + p.path)
		if u.clicked(gtx, btn) {
			p.selected, p.item = newKey, nil
			gtx.Execute(key.FocusCmd{Tag: &p.task})
		}
		return layout.Inset{Left: 14}.Layout(gtx, func(gtx C) D {
			return u.pressable(gtx, btn, p.selected == newKey, 5, stretch(inset(3, 8, u.text(sizeSmall, u.p.Accent, "+ New intent"))))
		})
	}
}

func (u *UI) foldRow(p *project, n int) W {
	return func(gtx C) D {
		btn := u.clicks.of("task/fold/" + p.path)
		if u.clicked(gtx, btn) {
			p.showDone = !p.showDone
		}
		label := "▸ Done (" + strconv.Itoa(n) + ")"
		if p.showDone || u.settings.ShowLanded {
			label = "▾ Done (" + strconv.Itoa(n) + ")"
		}
		return layout.Inset{Left: 14}.Layout(gtx, func(gtx C) D {
			return u.pressable(gtx, btn, false, 5, stretch(inset(3, 8, u.text(sizeSmall, u.p.Muted, label))))
		})
	}
}

func (u *UI) taskRow(p *project, key, title, state string, c *workspace.Change) W {
	return func(gtx C) D {
		btn := u.clicks.of("task/" + p.path + "/" + key)
		if u.clicked(gtx, btn) {
			p.show(key, c)
		}
		on := p.selected == key
		line := func(gtx C) D {
			return u.pressable(gtx, btn, on, 5, stretch(inset(3, 8, func(gtx C) D {
				// What the task is for, in a line; how it stands is its dot's
				// colour, and what it cost is the costs' to say.
				return layout.Flex{Alignment: layout.Start, Gap: gtx.Dp(8)}.Layout(gtx,
					layout.Rigid(inset(5, 0, dot(u.stateColor(state), 7))),
					layout.Flexed(1, u.oneLine(sizeBody, u.p.Text, title)),
					layout.Rigid(u.mark(p, state, c)),
				)
			})))
		}
		// What is done to the task is done in its progress, where it is
		// seen going; its row is what it is for.
		return layout.Inset{Left: 14}.Layout(gtx, line)
	}
}

// main is the open project: the task on view, with the box for the next
// task under it, and beside it what the task and the project have cost.
func (u *UI) main(gtx C) D {
	if u.cur != nil {
		u.keepTab(u.cur)
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(u.tabBar),
		layout.Flexed(1, u.view),
	)
}

// view is what is under the tabs: the settings, the project's overview, a
// new intent, or the task on view in its panes.
func (u *UI) view(gtx C) D {
	if u.preferring {
		return u.onCard(gtx, u.settingsView)
	}
	p := u.cur
	if p == nil {
		return inset(gutter, gutter, u.text(sizeBody, u.p.Muted, "Add a project with + on the left: the folder of a repository you want to work on."))(gtx)
	}
	switch p.selected {
	case "":
		return u.onCard(gtx, func(gtx C) D { return u.projectView(gtx, p) })
	case newKey:
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Flexed(1, func(gtx C) D { return u.onCard(gtx, u.newIntentView(p)) }),
			layout.Rigid(func(gtx C) D {
				return layout.Inset{Left: paneGap, Right: paneGap, Bottom: paneGap}.Layout(gtx,
					u.paneCard(true, inset(6, 8, u.composer(p))))
			}),
		)
	}
	s, ok := p.shownOf()
	if !ok {
		p.selected = ""
		return u.onCard(gtx, func(gtx C) D { return u.projectView(gtx, p) })
	}
	// The task's windows fill the view; the box the person writes in is
	// the conversation's window's own.
	g := gtx.Dp(paneGap)
	inner := gtx
	inner.Constraints = layout.Exact(gtx.Constraints.Max.Sub(image.Pt(2*g, 2*g)))
	defer op.Offset(image.Pt(g, g)).Push(gtx.Ops).Pop()
	u.taskWindows(inner, p, s)
	return D{Size: gtx.Constraints.Max}
}

// waitingRows is a row for each task waiting for the person, in every
// project: what it asks, and a click opens it at the phase that asks.
func (u *UI) waitingRows() []W {
	var out []W
	for _, p := range u.projects {
		if p.run == nil {
			continue
		}
		v := p.run.View()
		if v.Finished || v.Question == "" {
			continue
		}
		btn := u.clicks.of("waiting/" + p.path)
		out = append(out, func(gtx C) D {
			if u.clicked(gtx, btn) {
				u.showIn(p, runKey, p.live)
			}
			on := u.cur == p && p.selected == runKey && !u.preferring
			return u.pressable(gtx, btn, on, 6, stretch(box(u.p.NoteSoft, colorNRGBA{}, 6, 8, column(2,
				row(6, u.strong(sizeSmall, u.p.Note, "!"), u.oneLine(sizeSmall, u.p.Text, v.Statement)),
				u.oneLine(sizeSmall, u.p.Muted, p.name+" · "+waitingFor(v))))))
		})
	}
	return out
}

// waitingFor is what a run waits on the person for, in a few words.
func waitingFor(v service.State) string {
	if v.Areas[5] == protocol.Waiting {
		return "judge the finished change"
	}
	return "accept the specification"
}

// taskTitle is what a task is called where it is listed: what it was
// for in the person's own words, its intent, or, where neither was
// written, its folder's name.
func taskTitle(c *workspace.Change) string {
	if said := saidOf(c); said != "" {
		return said
	}
	if i := intentOf(c); i != "" {
		return i
	}
	return c.Name()
}

// onCard lays w on one card filling the room, with the ground round it.
func (u *UI) onCard(gtx C, w W) D {
	return layout.UniformInset(paneGap).Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min = gtx.Constraints.Max
		return u.paneCard(true, func(gtx C) D {
			gtx.Constraints.Min = gtx.Constraints.Max
			return w(gtx)
		})(gtx)
	})
}

// invalidate asks for a new frame, when there is a window to draw it in.
// bounds is the person's tuning as the service last said it, every field
// set; the defaults until it has said.
func (u *UI) bounds() tuning.Set {
	if t := u.here(); t != nil {
		if c := t.carriedWith.Load(); c != nil {
			return c.Tuning.Filled()
		}
	}
	return tuning.Set{}.Filled()
}

func (u *UI) invalidate() {
	u.docs.bump()
	if u.win != nil {
		u.win.Invalidate()
	}
}

// Main hands the main thread to the windowing system, which some platforms
// require, and does not return. Run is called on another goroutine.
func Main() { app.Main() }
