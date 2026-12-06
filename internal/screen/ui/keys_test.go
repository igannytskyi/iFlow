package ui

import (
	"path/filepath"
	"testing"

	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"

	"github.com/igannytskyi/iflow/internal/method/gate"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// A shortcut pressed on the keyboard reaches the dispatcher through the
// window's router, modifiers and all — not only when called by hand.
func TestShortcutsArriveThroughTheRouter(t *testing.T) {
	greeting := filepath.Join(gate.Home(), "examples", "greeting")
	u := testUI(t, nil, greeting, t.TempDir())
	var r input.Router
	frame := func() {
		var ops op.Ops
		gtx := layout.Context{Ops: &ops, Source: r.Source()}
		u.keys(gtx)
		r.Frame(&ops)
	}
	frame()
	r.Queue(key.Event{Name: "N", Modifiers: key.ModShortcut, State: key.Press})
	frame()
	if u.cur.selected != newKey {
		t.Errorf("Cmd/Ctrl+N did not open a new intent: selected %q", u.cur.selected)
	}
	r.Queue(key.Event{Name: "2", Modifiers: key.ModShortcut, State: key.Press})
	frame()
	if u.cur != u.projects[1] {
		t.Error("Cmd/Ctrl+2 did not choose the second project")
	}
	u.preferring = true
	r.Queue(key.Event{Name: key.NameEscape, State: key.Press})
	frame()
	if u.preferring {
		t.Error("Escape did not close the settings")
	}
}

// The field a project's path is typed in closes on Escape, before anything
// else Escape would close, and keeps nothing typed.
func TestEscapeClosesThePathField(t *testing.T) {
	greeting := filepath.Join(gate.Home(), "examples", "greeting")
	k := &keyboard{t: t, u: testUI(t, nil, greeting)}
	k.u.addingTo, k.u.addMode, k.u.focusPath = k.u.sites[0], addFolder, true
	k.u.preferring = true
	k.frame()
	k.typed("/somewhere")
	if got := k.u.adding.Text(); got != "/somewhere" {
		t.Fatalf("the path field, opened, holds %q: it did not take the keyboard", got)
	}
	k.press(key.NameEscape, 0)
	if k.u.addingTo != nil {
		t.Fatal("Escape left the path field open")
	}
	if k.u.adding.Text() != "" {
		t.Errorf("the path field keeps %q after it closed", k.u.adding.Text())
	}
	if !k.u.preferring {
		t.Error("Escape closed the settings too, not the path field alone")
	}
}

// A server's repositories are found by any part of their name, whatever
// its case.
func TestRepositoriesAreFoundByWhatIsTyped(t *testing.T) {
	list := []protocol.Repository{{Name: "igannytskyi/PyCert"}, {Name: "igannytskyi/iFlow"}, {Name: "acme/tool"}}
	got := reposMatching(list, " flow")
	if len(got) != 1 || got[0].Name != "igannytskyi/iFlow" {
		t.Errorf("found %v", got)
	}
	if got := reposMatching(list, "IGANNYTSKYI"); len(got) != 2 {
		t.Errorf("found %v", got)
	}
	if got := reposMatching(list, ""); len(got) != 3 {
		t.Errorf("nothing typed found %v", got)
	}
}
