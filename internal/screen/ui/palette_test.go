package ui

import (
	"image"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"

	"github.com/igannytskyi/iflow/internal/method/gate"
)

// keyboard drives a UI's whole frames through a router, as the window's
// keyboard does.
type keyboard struct {
	t *testing.T
	u *UI
	r input.Router
}

func (k *keyboard) frame() {
	var ops op.Ops
	gtx := layout.Context{Ops: &ops, Source: k.r.Source(), Now: time.Now(),
		Constraints: layout.Exact(image.Pt(1440, 900))}
	k.u.frame(gtx)
	k.r.Frame(&ops)
}

func (k *keyboard) press(name key.Name, mods key.Modifiers) {
	k.r.Queue(key.Event{Name: name, Modifiers: mods, State: key.Press})
	k.frame()
}

func (k *keyboard) typed(s string) {
	k.r.Queue(key.EditEvent{Text: s})
	k.frame()
}

// The palette opens on Shift and the shortcut modifier with P, takes the
// line typed in, and Enter runs what matches: here, the settings.
func TestThePaletteRunsWhatIsTyped(t *testing.T) {
	greeting := filepath.Join(gate.Home(), "examples", "greeting")
	k := &keyboard{t: t, u: testUI(t, nil, greeting, t.TempDir())}
	k.frame()
	k.press("P", key.ModShortcut|key.ModShift)
	if !k.u.commands.open {
		t.Fatal("Shift+Cmd+P did not open the palette")
	}
	k.frame() // the line takes the focus
	k.typed("settings")
	if got := k.u.commands.query.Text(); got != "settings" {
		t.Fatalf("the palette's line holds %q, want what was typed", got)
	}
	k.press(key.NameReturn, 0)
	if k.u.commands.open {
		t.Error("Enter did not close the palette")
	}
	if !k.u.preferring {
		t.Error("Enter did not run the command that matched: the settings are not open")
	}
}

// Down marks the next command, Enter runs the one marked, and Escape
// closes the palette before anything else it would close.
func TestThePalettesMarkMovesAndEscapeClosesIt(t *testing.T) {
	greeting := filepath.Join(gate.Home(), "examples", "greeting")
	k := &keyboard{t: t, u: testUI(t, nil, greeting, t.TempDir())}
	k.frame()
	k.press("P", key.ModShortcut|key.ModShift)
	k.frame()
	k.typed("go to")
	k.press(key.NameDownArrow, 0)
	if k.u.commands.at != 1 {
		t.Fatalf("Down left the mark at %d, want 1", k.u.commands.at)
	}
	k.press(key.NameReturn, 0)
	if k.u.cur != k.u.projects[1] {
		t.Error("Enter did not go to the second project, the one marked")
	}
	k.press("P", key.ModShortcut|key.ModShift)
	k.u.preferring = true
	k.press(key.NameEscape, 0)
	if k.u.commands.open || !k.u.preferring {
		t.Errorf("Escape: palette open %v, settings open %v; want the palette closed and the settings left", k.u.commands.open, k.u.preferring)
	}
}

// A command matches when every word typed is in its name or what it acts
// on, whatever the case; the order is the list's.
func TestACommandMatchesEveryWordTyped(t *testing.T) {
	list := []command{{name: "New intent", hint: "greeting"}, {name: "Go to greeting", hint: "/x/greeting"}, {name: "Settings"}}
	names := func(cs []command) []string {
		var out []string
		for _, c := range cs {
			out = append(out, c.name)
		}
		return out
	}
	for q, want := range map[string][]string{
		"":             {"New intent", "Go to greeting", "Settings"},
		"GREET":        {"New intent", "Go to greeting"},
		"greeting go":  {"Go to greeting"},
		"nothing here": nil,
		"  settings  ": {"Settings"},
	} {
		if got := names(matching(list, q)); !slices.Equal(got, want) {
			t.Errorf("matching %q = %v, want %v", q, got, want)
		}
	}
}

// The shortcut modifier with a full stop turns the sidebar to the Activity
// and back; the Activity lists every task of every project in its group.
func TestTheActivityListsEveryTaskByPriority(t *testing.T) {
	greeting := filepath.Join(gate.Home(), "examples", "greeting")
	k := &keyboard{t: t, u: testUI(t, nil, t.TempDir(), greeting)}
	k.frame()
	k.press(".", key.ModShortcut)
	if !k.u.activity {
		t.Fatal("Cmd+. did not turn the sidebar to the Activity")
	}
	all := k.u.everyTask()
	if len(all) == 0 {
		t.Fatal("no task of the example project is in the Activity, though it is not the current one")
	}
	for _, e := range all {
		if !slices.ContainsFunc(priorities, func(g struct{ state, name string }) bool { return g.state == e.state }) {
			t.Errorf("task %q stands %q, which no group of the Activity lists", e.title, e.state)
		}
	}
	k.press(".", key.ModShortcut)
	if k.u.activity {
		t.Error("a second Cmd+. did not turn the sidebar back to the projects")
	}
}

// The Activity and the palette over it are drawn.
func TestTheActivityAndThePaletteRender(t *testing.T) {
	pt := newPainter(t)
	greeting := filepath.Join(gate.Home(), "examples", "greeting")
	u := testUI(t, nil, greeting, t.TempDir())
	u.activity = true
	pt.paint(u, "activity")
	u.openCommands()
	u.commands.query.SetText("greet")
	pt.paint(u, "palette")
}
