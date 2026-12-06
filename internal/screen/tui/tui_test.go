package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/igannytskyi/iflow/internal/agent/harness"
	"github.com/igannytskyi/iflow/internal/agent/llm"
	"github.com/igannytskyi/iflow/internal/agent/models"
	"github.com/igannytskyi/iflow/internal/flow"
	"github.com/igannytskyi/iflow/internal/method/meta"
	"github.com/igannytskyi/iflow/internal/service"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

func TestTheTerminalIsKnownByWhatItSays(t *testing.T) {
	for _, c := range []struct {
		env    map[string]string
		name   string
		notify bool
	}{
		{map[string]string{"TERM_PROGRAM": "ghostty"}, "Ghostty", true},
		{map[string]string{"TERM": "xterm-kitty"}, "kitty", true},
		{map[string]string{"TERM_PROGRAM": "WezTerm"}, "WezTerm", true},
		{map[string]string{"TERM_PROGRAM": "iTerm.app"}, "iTerm2", true},
		{map[string]string{"TERM": "xterm-256color"}, "a terminal", false},
	} {
		got := detect(func(k string) string { return c.env[k] })
		if got.name != c.name || (got.notify != nil) != c.notify {
			t.Errorf("%v is %q (notifies %v), want %q (%v)", c.env, got.name, got.notify != nil, c.name, c.notify)
		}
	}
	plain := detect(func(string) string { return "" })
	if plain.link("/a/change.md", "the task") != "the task" {
		t.Error("a terminal that opens no links was given one")
	}
	if l := detect(func(k string) string { return map[string]string{"TERM_PROGRAM": "ghostty"}[k] }).link("/a/change.md", "the task"); !strings.Contains(l, "\x1b]8;;file://") || !strings.Contains(l, "/a/change.md") {
		t.Errorf("no link to the file: %q", l)
	}
	if n := osc777("waiting; now", "a\x07b"); strings.Count(n, "\x07") != 1 {
		t.Errorf("a notification's words ended its sequence early: %q", n)
	}
}

// fakeRun asks one question and lands on the answer; one unit's agent acts.
type fakeRun struct {
	mu      sync.Mutex
	v       flow.View
	answer  chan bool
	changed func()
}

func (r *fakeRun) Start(ctx context.Context) error {
	r.mu.Lock()
	r.v.Steps = append(r.v.Steps, flow.Step{Area: 1, Text: "asking the author"})
	r.v.Areas[1], r.v.Question = flow.Waiting, "Accept the specification?"
	r.v.Agent = map[string][]harness.Event{"WU-001-02": {{Kind: "called", Tool: "Write", Detail: "greet.go"}}}
	r.mu.Unlock()
	r.changed()
	select {
	case <-r.answer:
	case <-ctx.Done():
		return ctx.Err()
	}
	r.mu.Lock()
	r.v.Question, r.v.Areas[1], r.v.Areas[6] = "", flow.Done, flow.Done
	r.v.Steps = append(r.v.Steps, flow.Step{Area: 6, Text: "landed"})
	r.mu.Unlock()
	return nil
}

func (r *fakeRun) View() flow.View {
	r.mu.Lock()
	defer r.mu.Unlock()
	v := r.v
	v.Steps = append([]flow.Step(nil), r.v.Steps...)
	return v
}
func (r *fakeRun) Accept()                        { r.answer <- true }
func (r *fakeRun) Refuse(string, []meta.LineNote) { r.answer <- false }

type fakeMaker struct{}

func (fakeMaker) New(p protocol.StartParams, changed func()) (service.Run, error) {
	return &fakeRun{v: flow.View{Repo: p.Project, Statement: p.Statement}, answer: make(chan bool), changed: changed}, nil
}
func (fakeMaker) Resume(string, []string, func()) (service.Run, error) { return nil, errors.New("no") }
func (fakeMaker) Reopen(string, int, string, []string, func()) (service.Run, error) {
	return nil, errors.New("no")
}

func (fakeMaker) Describe(context.Context, string) error { return errors.New("not here") }
func (fakeMaker) Choice() protocol.Choice                { return protocol.Choice{Author: "a fake"} }

// drive applies msg and what its commands answer, as the program would.
// What waits on the service — told by moved — is the test's to feed: what
// a run's move asks is never run here.
func drive(m Model, msg tea.Msg) Model {
	next, cmd := m.Update(msg)
	m = next.(Model)
	if _, wait := msg.(movedMsg); wait {
		return m
	}
	return run(m, cmd)
}

func run(m Model, cmd tea.Cmd) Model {
	if cmd == nil {
		return m
	}
	switch out := cmd().(type) {
	case nil:
	case tea.BatchMsg:
		for _, c := range out {
			m = run(m, c)
		}
	default:
		m = drive(m, out)
	}
	return m
}

func key(m Model, keys ...string) Model {
	for _, k := range keys {
		switch k {
		case "enter":
			m = drive(m, tea.KeyMsg{Type: tea.KeyEnter})
		case "esc":
			m = drive(m, tea.KeyMsg{Type: tea.KeyEsc})
		default:
			m = drive(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
		}
	}
	return m
}

// A task typed on the screen is started in the service; the screen shows
// it, its unit's agent and the question; a is the answer, and the screen
// shows the run landed.
func TestTheScreenCarriesATask(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dir, err := os.MkdirTemp("/tmp", "iflow-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	socket := filepath.Join(dir, "s.sock")
	l, err := service.Listen(ctx, socket)
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = service.New(ctx, service.Config{Maker: fakeMaker{}, Person: "a test"}).Serve(ctx, l) }()
	moved := make(chan string, 64)
	client, err := service.Dial(ctx, socket, "a test", func(run string) { moved <- run })
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	m := New(ctx, client, moved, "/estate", Terminal)
	m.term = terminal{name: "a terminal"}
	m = drive(m, tea.WindowSizeMsg{Width: 140, Height: 30})
	m = drive(m, m.listProjects())
	if !strings.Contains(m.View(), "press n") || !strings.Contains(m.View(), "▾ estate") {
		t.Fatalf("an empty project does not say how to begin:\n%s", m.View())
	}
	m = key(m, "n")
	for _, r := range "shout the greeting" {
		m = key(m, string(r))
	}
	m = key(m, "enter")
	waitFor(t, &m, moved, func(v string) bool { return strings.Contains(v, "waiting for you") })
	m = key(m, "4") // the execution: the unit and its agent
	v := m.View()
	for _, want := range []string{"? shout the greeting", "1 spec ?", "WU-001-02", "› write greet.go", "[a] accept"} {
		if !strings.Contains(v, want) {
			t.Errorf("the screen does not show %q:\n%s", want, v)
		}
	}
	m = key(m, "a")
	waitFor(t, &m, moved, func(v string) bool { return strings.Contains(v, "6 land ✓") })
}

// waitFor applies what the service tells until the screen shows what ok
// asks.
func waitFor(t *testing.T, m *Model, moved chan string, ok func(string) bool) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for !ok(m.View()) {
		select {
		case run := <-moved:
			*m = drive(*m, movedMsg(run))
		case <-deadline:
			t.Fatalf("the screen never showed it:\n%s", m.View())
		}
	}
}

// The projects the screen opens on are shown with their changes, newest
// first; a change opened is read area by area — its specification, its
// units and their briefs, its verdicts, its record — beside what it cost.
func TestTheScreenOpensAChangeAreaByArea(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dir, err := os.MkdirTemp("/tmp", "iflow-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	socket := filepath.Join(dir, "s.sock")
	l, err := service.Listen(ctx, socket)
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = service.New(ctx, service.Config{Maker: fakeMaker{}, Person: "a test"}).Serve(ctx, l) }()
	client, err := service.Dial(ctx, socket, "a test", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	greeting, err := filepath.Abs("../../../examples/greeting")
	if err != nil {
		t.Fatal(err)
	}
	m := New(ctx, client, make(chan string), greeting, Terminal)
	m.term = terminal{name: "a terminal"}
	m = drive(m, tea.WindowSizeMsg{Width: 180, Height: 40})
	m = drive(m, m.listProjects())
	m = key(m, "enter")
	show := func(what string, wants ...string) {
		t.Helper()
		v := m.View()
		if os.Getenv("IFLOW_SHOW") != "" {
			t.Log(what + "\n" + v)
		}
		for _, want := range wants {
			if !strings.Contains(v, want) {
				t.Errorf("%s does not show %q:\n%s", what, want, v)
			}
		}
	}
	show("the landing", "▾ greeting", "6 land ✓", "record", "landing", "cost", "by area")
	m = key(m, "1")
	show("the specification", "When nobody is named")
	m = key(m, "2")
	show("the plan", "WU-00", "scope:")
	m = key(m, "5")
	show("the assurance", "CR-00", "met")
	m = key(m, "4")
	show("the execution", "WU-00", "its agent")
	m = key(m, "d")
	show("what the first unit changed", "what it changed", "greeting_trim_test.go  how it stood before is not kept", "d for its agent")
	m = key(m, "j")
	show("what the second unit changed", "WU-002-02 · what it changed", "greeting.go  +", "@@", "+import \"strings\"", "name = strings.TrimSpace(name)")
	m = key(m, "d")
	show("its agent again", "its agent")
	m = key(m, "esc")
	if m.focus != onList {
		t.Error("esc did not go back to the list")
	}
	m = key(m, "c")
	show("the conversation, beside the task", "talk about the project", "▾ greeting")
	m = key(m, "esc")
	if m.mode != reading || !m.chatOpen {
		t.Error("esc did not leave the line typed on, the conversation still open")
	}
	m = key(m, "esc")
	if m.chatOpen {
		t.Error("a second esc did not close the conversation")
	}

	// The mouse: a click on a task opens it; a click on an area opens that.
	m = drive(m, tea.MouseMsg{X: 4, Y: m.layout().top + 1, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	if m.focus != onTask || m.sel != 0 {
		t.Fatalf("a click on the first task did not open it: focus %d, task %d", m.focus, m.sel)
	}
	lay := m.layout()
	_, task0, _ := m.current()
	labels := m.areaLabels(task0)
	x := lay.side + 3 + ansi.StringWidth(labels[0]) + 2 + 1 // inside the second area's name
	m = drive(m, tea.MouseMsg{X: x, Y: lay.top, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	if m.area != 2 {
		t.Errorf("a click on the plan's name opened area %d", m.area)
	}
}

// o reads the change described here, in the terminal: the specification's
// area, from its top — nothing is opened outside the screen.
func TestOReadsTheSpecificationInTheTerminal(t *testing.T) {
	m := New(context.Background(), &service.Client{}, nil, "/estate", Terminal) // a client told of no run
	m.projects = []protocol.Project{{Path: "/estate", Name: "estate", Changes: []protocol.Change{{Dir: "/estate/changes/x", Statement: "x"}}}}
	m.docs["/estate/changes/x"] = protocol.ChangeDoc{Change: protocol.Change{Dir: "/estate/changes/x"}, Document: "# The change\n\nIt greets."}
	m.area, m.scroll = 4, 7
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("o")})
	m = next.(Model)
	if m.focus != onTask || m.area != 1 || m.scroll != 0 || cmd != nil {
		t.Errorf("o did not show the specification from its top: focus %d, area %d, scroll %d", m.focus, m.area, m.scroll)
	}
}

// Nothing said is cut: a task's words too long for its line go on to the
// next, in the list as in the task, and the screen shows no ellipsis.
func TestNothingIsCut(t *testing.T) {
	long := "make the greeting say good morning, good afternoon or good evening by the hour of the person's own clock, and keep every other greeting as it is"
	m := New(context.Background(), &service.Client{}, nil, "/estate", Terminal)
	m.projects = []protocol.Project{{Path: "/estate", Name: "estate", Changes: []protocol.Change{
		{Dir: "/estate/changes/x", Statement: long, State: protocol.Stopped, Reached: 2}}}}
	m.docs["/estate/changes/x"] = protocol.ChangeDoc{Change: protocol.Change{Dir: "/estate/changes/x"},
		Record: []protocol.Crossing{{N: 1, At: "2026-11-22", Stage: "intent", Note: long}}}
	m = drive(m, tea.WindowSizeMsg{Width: 100, Height: 40})
	m = key(m, "enter", "6")
	v := ansi.Strip(m.View())
	if os.Getenv("IFLOW_SHOW") != "" {
		t.Log("\n" + v)
	}
	if strings.Contains(v, "…") {
		t.Errorf("something is cut:\n%s", v)
	}
	for _, word := range []string{"evening", "clock,", "other"} {
		if strings.Count(v, word) < 2 { // the list and the record; the task says no title of its own
			t.Errorf("%q is not shown in the list and the record:\n%s", word, v)
		}
	}
}

// What a model or a page wrote reaches the terminal as text: no escape
// sequence of its own, and a link only to a page of the web.
func TestWhatTheWebWroteIsShownAsText(t *testing.T) {
	if got := printable("ok\x1b]0;owned\x07 done\n"); got != "ok]0;owned done\n" {
		t.Errorf("an escape reached the terminal: %q", got)
	}
	term := terminal{links: true}
	for _, address := range []string{"javascript:alert(1)", "file:///etc/passwd", "https://", "not a url"} {
		if got := term.webLink(address, "words"); got != "words" {
			t.Errorf("%q was linked: %q", address, got)
		}
	}
	if got := term.webLink("https://go.dev/doc", "words"); !strings.Contains(got, "\x1b]8;;https://go.dev/doc\x1b\\") {
		t.Errorf("a page of the web was not linked: %q", got)
	}
}

// The conversation is a column of its own on the right, the whole height,
// its line typed on at its own foot; its edge is dragged to widen it.
func TestTheConversationIsAColumnOfItsOwn(t *testing.T) {
	m := New(context.Background(), &service.Client{}, nil, "/estate", Terminal)
	m.projects = []protocol.Project{{Path: "/estate", Name: "estate"}}
	m = drive(m, tea.WindowSizeMsg{Width: 200, Height: 40})
	m.chatOpen = true
	m, _ = m.begin(asking, "")
	l := m.layout()
	if l.chat < minChat || l.chatX+l.chat != m.width || l.side+3+l.mid+3 > l.chatX {
		t.Fatalf("the conversation is not a column on the right: %+v", l)
	}
	rows := strings.Split(ansi.Strip(m.View()), "\n")
	if len(rows) != m.height {
		t.Errorf("the screen is %d lines, not %d", len(rows), m.height)
	}
	last := rows[l.top+l.body-1]
	if at := strings.Index(last, "›"); at < 0 || ansi.StringWidth(last[:at]) < l.chatX {
		t.Errorf("the line typed on is not at the conversation's own foot:\n%s", last)
	}
	if !strings.Contains(rows[l.top], "talk about the project") {
		t.Errorf("the conversation does not begin at the top of its column:\n%s", rows[l.top])
	}
	if foot := strings.Join(m.foot(), " "); !strings.Contains(foot, "enter sends") {
		t.Errorf("the foot does not say what the keys do in the conversation: %s", foot)
	}

	m = drive(m, tea.MouseMsg{X: l.chatX - 2, Y: l.top + 3, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m = drive(m, tea.MouseMsg{X: m.width - 71, Y: l.top + 3, Button: tea.MouseButtonLeft, Action: tea.MouseActionMotion})
	m = drive(m, tea.MouseMsg{X: m.width - 71, Y: l.top + 3, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	if got := m.layout().chat; got != 70 || m.dragging {
		t.Errorf("dragged to 70 columns, the conversation is %d wide (dragging %v)", got, m.dragging)
	}
	if m = m.chatScrolled(50); m.chatScroll != 0 {
		t.Errorf("an empty conversation scrolled back %d lines", m.chatScroll)
	}
}

// The conversation opened leaves the costs where they were: it takes its
// room from the task.
func TestTheConversationLeavesTheCosts(t *testing.T) {
	m := New(context.Background(), &service.Client{}, nil, "/estate", Terminal)
	m.projects = []protocol.Project{{Path: "/estate", Name: "estate"}}
	m = drive(m, tea.WindowSizeMsg{Width: 200, Height: 40})
	closed := m.layout()
	m.chatOpen = true
	open := m.layout()
	if closed.costs == 0 || open.costs != closed.costs {
		t.Errorf("the costs were %d wide, and %d with the conversation open", closed.costs, open.costs)
	}
	if open.side+3+open.mid+3+open.costs+3+open.chat != m.width || open.mid < minMid {
		t.Errorf("the columns do not fill the screen: %+v", open)
	}
}

// Whatever the conversation holds — tabs, a word wider than its column,
// more than it can show — and however far it is scrolled, its column is
// exactly its height, the line typed on its last.
func TestTheLineTypedOnIsAlwaysThere(t *testing.T) {
	m := New(context.Background(), &service.Client{}, nil, "/estate", Terminal)
	m.chatOpen = true
	m, _ = m.begin(asking, "")
	var msgs []protocol.ChatMessage
	for i := range 30 {
		msgs = append(msgs, protocol.ChatMessage{Role: "model", Text: fmt.Sprintf("answer %d\n\tfunc f() {\n\t\treturn %s\n\t}", i, strings.Repeat("x", 120))})
	}
	s := protocol.ChatState{Messages: msgs}
	for _, back := range []int{0, 5, 40, 1000} {
		m.chatScroll = back
		rows := strings.Split(ansi.Strip(m.chatView(40, 20, s)), "\n")
		if len(rows) != 20 || !strings.HasPrefix(rows[19], "›") {
			t.Errorf("scrolled back %d, the column is %d lines and ends %q", back, len(rows), rows[len(rows)-1])
		}
		for _, r := range rows {
			if ansi.StringWidth(r) != 40 {
				t.Errorf("a line is %d wide, not 40: %q", ansi.StringWidth(r), r)
				break
			}
		}
	}
}

// The open conversation follows what is on view: a task clicked, its own;
// the project clicked, the project's.
func TestTheConversationFollowsTheTaskOnView(t *testing.T) {
	m := New(context.Background(), &service.Client{}, nil, "/estate", Terminal)
	m.projects = []protocol.Project{{Path: "/estate", Name: "estate", Changes: []protocol.Change{
		{Dir: "/estate/changes/a", Statement: "a"}, {Dir: "/estate/changes/b", Statement: "b"}}}}
	m = drive(m, tea.WindowSizeMsg{Width: 200, Height: 30})
	m.chatOpen, m.talking = true, protocol.ChatRef{Project: "/estate"}
	top := m.layout().top
	for _, c := range []struct {
		row  int
		want string
	}{{1, "/estate/changes/a"}, {2, "/estate/changes/b"}, {0, ""}} {
		row, want := c.row, c.want
		m = drive(m, tea.MouseMsg{X: 4, Y: top + row, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
		if m.talking.Dir != want {
			t.Errorf("a click on row %d left the conversation on %q, not %q", row, m.talking.Dir, want)
		}
	}
}

// With the conversation open the middle narrows and the areas take two
// lines: a click on each area still opens it, where it was drawn.
func TestEveryAreaAnswersAClickWhereverItIsDrawn(t *testing.T) {
	for _, width := range []int{200, 120, 90} {
		m := New(context.Background(), &service.Client{}, nil, "/estate", Terminal)
		m.projects = []protocol.Project{{Path: "/estate", Name: "estate", Changes: []protocol.Change{{Dir: "/estate/changes/x", Statement: "x"}}}}
		m = drive(m, tea.WindowSizeMsg{Width: width, Height: 40})
		m.chatOpen, m.talking = true, protocol.ChatRef{Project: "/estate"}
		m.focus = onTask
		l := m.layout()
		_, task0, _ := m.current()
		_, hits := m.headOf(task0, l.mid)
		for _, h := range hits {
			m.area = 0
			m = drive(m, tea.MouseMsg{X: l.side + 3 + h.from, Y: l.top + h.line, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
			if m.area != h.area {
				t.Errorf("width %d: a click on area %d, drawn on line %d, opened %d", width, h.area, h.line, m.area)
			}
		}
		if width == 90 && hits[len(hits)-1].line == 0 {
			t.Errorf("at width %d the areas were expected on more than one line, the case this guards", width)
		}
	}
}

// Scrolled past its end, the task's area does not keep counting: the first
// step back moves it back.
func TestScrollingBackMovesAtOnce(t *testing.T) {
	m := New(context.Background(), &service.Client{}, nil, "/estate", Terminal)
	m.projects = []protocol.Project{{Path: "/estate", Name: "estate", Changes: []protocol.Change{{Dir: "/estate/changes/x", Statement: "x"}}}}
	m.docs["/estate/changes/x"] = protocol.ChangeDoc{Change: protocol.Change{Dir: "/estate/changes/x"}, Document: "# The change\n\n" + strings.Repeat("A line of the specification.\n\n", 80)}
	m = drive(m, tea.WindowSizeMsg{Width: 120, Height: 30})
	m.focus, m.area = onTask, 1
	for range 200 {
		m = key(m, "j")
	}
	end := m.scroll
	m = key(m, "k")
	if end == 0 || m.scroll != end-1 {
		t.Errorf("scrolled to %d at the end, one step back is %d", end, m.scroll)
	}
}

// Every setting the window has is in the terminal, switched where it
// stands and saved at once where the window keeps it.
func TestTheSettingsAreSwitchedInTheTerminal(t *testing.T) {
	file := filepath.Join(t.TempDir(), "models.json")
	models.SetFile(file)
	defer models.SetFile("")
	m := New(context.Background(), &service.Client{}, nil, "/estate", Terminal)
	m.projects = []protocol.Project{{Path: "/estate", Name: "estate"}}
	m = drive(m, tea.WindowSizeMsg{Width: 160, Height: 40})
	m = key(m, ",")
	if !m.settingsOpen || !strings.Contains(ansi.Strip(m.View()), "budget") {
		t.Fatal(", did not open the settings")
	}
	at := func(name string) int {
		return slices.IndexFunc(settings, func(s setting) bool { return s.name == name })
	}
	for range at("budget") {
		m = key(m, "j")
	}
	m = drive(m, tea.KeyMsg{Type: tea.KeyRight})
	for range at("review") - at("budget") {
		m = key(m, "j")
	}
	m = drive(m, tea.KeyMsg{Type: tea.KeyEnter})
	// A click on the provider's line switches it.
	l := m.layout()
	m.setRow = at("provider")
	m = drive(m, tea.MouseMsg{X: l.side + 5, Y: l.top + 2 + at("provider"), Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	c, err := models.Load()
	if err != nil {
		t.Fatal(err)
	}
	// The cheapest by default, the click goes on to the fastest.
	if c.BudgetUSD != 3 || c.ReviewRounds != 2 || c.RouteOf() != llm.Fastest {
		t.Errorf("not saved as switched: budget %v, review %d, route %v", c.BudgetUSD, c.ReviewRounds, c.RouteOf())
	}
	m.setRow = at("colours")
	m = drive(m, tea.KeyMsg{Type: tea.KeyRight})
	if m.theme != Light {
		t.Error("the colours were not switched")
	}
	m = key(m, "esc")
	if m.settingsOpen {
		t.Error("esc did not close the settings")
	}
}

// The plan's units are drawn as their graph: a line a level, each unit
// after those it waits for, how it stands, and what the one at work does.
func TestTheUnitsAreDrawnAsTheirGraph(t *testing.T) {
	m := New(context.Background(), &service.Client{}, nil, "/estate", Terminal)
	doc := protocol.ChangeDoc{Plan: &meta.Plan{Units: []meta.WorkUnit{
		{ID: "WU-001-01", Kind: meta.ContractUnit},
		{ID: "WU-001-02", Kind: meta.TestsUnit, DependsOn: []string{"WU-001-01"}},
		{ID: "WU-001-03", Kind: meta.TestsUnit, DependsOn: []string{"WU-001-01"}},
		{ID: "WU-001-04", Kind: meta.CodeUnit, DependsOn: []string{"WU-001-01", "WU-001-02", "WU-001-03"}},
	}}, Execution: &meta.Execution{Runs: []meta.Run{{Unit: "WU-001-01", Terminal: meta.CandidateEnd, Candidate: "CA-001-01"}}}}
	s := service.State{}
	s.Agent = map[string][]protocol.Event{"WU-001-02": {{Kind: "called", Tool: "read_file", Detail: "greet.go"}}}
	got := ansi.Strip(strings.Join(m.unitGraph(doc, s, true, 120), "\n"))
	for _, want := range []string{"1 ✓ 01 contract", "2 ● 02 tests ←01   ○ 03 tests ←01", "3 ○ 04 code ←01,02,03", "● 02 now: read_file greet.go"} {
		if !strings.Contains(got, want) {
			t.Errorf("the graph lacks %q:\n%s", want, got)
		}
	}
}

// A specification reads in the terminal as it is written: its headings,
// its points under their marks, wrapped under themselves, and its tables
// as columns.
func TestTheSpecificationIsDrawnForTheTerminal(t *testing.T) {
	m := New(context.Background(), &service.Client{}, nil, "/estate", Terminal)
	doc := "# Greeting\n\n## Requirements\n\n1. **R1** the greeting says good morning before noon, whatever else it says after\n- a point\n\n| Criterion | Judge |\n|---|---|\n| CR-1 | the tests |\n"
	got := ansi.Strip(m.markdown(doc, 30))
	want := strings.Join([]string{
		"GREETING",
		"",
		"REQUIREMENTS",
		"",
		"1. R1 the greeting says good",
		"   morning before noon,",
		"   whatever else it says after",
		"• a point",
		"",
		"Criterion  Judge",
		"CR-1       the tests",
	}, "\n")
	if got != want {
		t.Errorf("markdown(…, 30) =\n%s\nwant\n%s", got, want)
	}
}
