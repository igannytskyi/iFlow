package rex

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/igannytskyi/iflow/internal/console"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// rexKeepingTabs is a rex program that keeps sessions, the tabs of each
// by their labels, with the layout each was made with and whether it was
// made focused, and the panes split into each tab after it was made.
type rexKeepingTabs struct {
	sessions map[string]map[string]newWindow // session → tab → how it was made
	order    map[string][]string             // session → its tabs, as made
	split    map[string][]string             // tab → the panes split into it, by label
	// clients are the clients attached, by id, each of a kind; selected,
	// by client, the tab it was asked to select.
	clients  map[string]string
	selected map[string]string
}

func keepingTabs() *rexKeepingTabs {
	return &rexKeepingTabs{sessions: map[string]map[string]newWindow{}, order: map[string][]string{}, split: map[string][]string{},
		clients: map[string]string{"mac": "app", "phone": "app", "script": "cli"}, selected: map[string]string{}}
}

// leaves is the labels of the panes of a layout, before to after.
func leaves(l layout) []string {
	if l.Split != nil {
		return append(leaves(l.Split.Before), leaves(l.Split.After)...)
	}
	return []string{l.Block.Label}
}

func (r *rexKeepingTabs) cli() CLI {
	return CLI{call: func(_ context.Context, args []string, in []byte) ([]byte, error) {
		switch args[2] {
		case "session.list":
			var out sessions
			for l := range r.sessions {
				out.Sessions = append(out.Sessions, struct {
					ID    string `json:"session_id"`
					Label string `json:"label"`
				}{"id-" + l, l})
			}
			return json.Marshal(out)
		case "session.create":
			var a newSession
			_ = json.Unmarshal(in, &a)
			r.sessions[a.Label] = map[string]newWindow{}
			return json.Marshal(sessionRef{Session: "id-" + a.Label})
		case "session.view":
			var a sessionRef
			_ = json.Unmarshal(in, &a)
			var view sessionView
			for _, l := range r.order[a.Session[3:]] {
				w := window{ID: l, Label: l}
				tiled := layer{Kind: "tiled"}
				labels := append(leaves(r.sessions[a.Session[3:]][l].Layout), r.split[l]...)
				var n *node
				for i, label := range slices.Backward(labels) {
					id := fmt.Sprintf("%s/%d", l, len(labels)-1-i)
					tiled.Blocks = append(tiled.Blocks, struct {
						ID    string `json:"block_id"`
						Label string `json:"label"`
					}{id, label})
					leaf := node{Block: id, Rect: [4]float64{0, 0, 1, 1}}
					if n == nil {
						n = &leaf
						continue
					}
					n = &node{Split: &struct {
						Before node `json:"before"`
						After  node `json:"after"`
					}{leaf, *n}}
				}
				tiled.Layout = *n
				w.Layers = []layer{tiled}
				view.Windows = append(view.Windows, w)
			}
			return json.Marshal(view)
		case "session.new_window":
			var a newWindow
			_ = json.Unmarshal(in, &a)
			s := a.Session[3:]
			r.sessions[s][a.Label] = a
			r.order[s] = append(r.order[s], a.Label)
		case "session.move_window":
			var a moveWindow
			_ = json.Unmarshal(in, &a)
			s := a.Session[3:]
			r.order[s] = append(slices.DeleteFunc(r.order[s], func(l string) bool { return l == a.Window }), a.Window)
		case "session.close_window":
			var a closeWindow
			_ = json.Unmarshal(in, &a)
			s := a.Session[3:]
			r.order[s] = slices.DeleteFunc(r.order[s], func(l string) bool { return l == a.Window })
			delete(r.sessions[s], a.Window)
		case "client.list":
			var out clientList
			for id, kind := range r.clients {
				c := out.Clients
				c = append(c, struct {
					ID   string `json:"client_id"`
					Info struct {
						Kind string `json:"kind"`
					} `json:"info"`
				}{ID: id})
				c[len(c)-1].Info.Kind = kind
				out.Clients = c
			}
			return json.Marshal(out)
		case "client.perform":
			var a struct {
				Client string   `json:"client_id"`
				Action string   `json:"action"`
				Args   selected `json:"args"`
			}
			_ = json.Unmarshal(in, &a)
			if a.Action == "session.select" {
				r.selected[a.Client] = a.Args.Session + "/" + a.Args.Window
			}
		case "session.new_split":
			var a newSplit
			_ = json.Unmarshal(in, &a)
			tab, _, _ := strings.Cut(a.Anchor, "/")
			r.split[tab] = append(r.split[tab], leaves(a.Layout)...)
			return json.Marshal(struct {
				Blocks []string `json:"block_ids"`
			}{[]string{fmt.Sprintf("%s/new%d", tab, len(r.split[tab]))}})
		}
		return []byte("{}"), nil
	}}
}

// iflow is the iflow program the tests lay out panes for.
var iflow = Program{Bin: "/bin/iflow", Path: []string{"/tools"}}

// change is a change's folder whose console has said something of each of
// whos.
func change(t *testing.T, whos ...string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "estate", "changes", "shout")
	box := filepath.Join(dir, artifact.ConsoleDir)
	if err := os.MkdirAll(box, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, who := range whos {
		if err := os.WriteFile(filepath.Join(box, console.Name(who)), []byte("said\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// Every intent still open is a tab of the one workbench, labelled with its
// name and made behind the tab shown: the intents on the left, the chat
// beside them, its git over how it goes on the right, in the shares
// agreed. Laid out again, it makes only what it lacks, closes the tab of
// an intent no longer open, and keeps the tabs in the order of the list.
func TestEveryOpenIntentIsATabOfTheWorkbench(t *testing.T) {
	t.Parallel()
	a, b := change(t), filepath.Join(t.TempDir(), "estate", "changes", "whisper")
	r := keepingTabs()
	ctx := context.Background()
	shown := []Shown{{projectOf(a), a}, {projectOf(b), b}}
	session, made, err := r.cli().Open(ctx, iflow, shown)
	if err != nil {
		t.Fatal(err)
	}
	if session != "id-"+Workbench || !slices.Equal(made, []string{"shout", "whisper"}) {
		t.Fatalf("opened %s with %v", session, made)
	}
	tab := r.sessions[Workbench]["shout"]
	if tab.Focus {
		t.Error("a tab was made in front of the one shown")
	}
	if got := leaves(tab.Layout); !slices.Equal(got, []string{labelIntents, labelPhases, labelChat, labelChanges, labelProgress}) {
		t.Errorf("the tab holds %v", got)
	}
	l := tab.Layout.Split
	if l.Ratio != listShare || l.Before.Split.Ratio != intentsShare || l.Before.Split.Direction != "vertical" || l.After.Split.Ratio != chatShare || l.After.Split.After.Split.Ratio != changesShare ||
		l.Direction != "horizontal" || l.After.Split.After.Split.Direction != "vertical" {
		t.Errorf("the tab is laid out %+v", l)
	}
	if got := l.After.Split.After.Split.Before.Block.Options; !slices.Equal(got.Command, []string{"/bin/iflow", "rex", "--pane", PaneChanges, a}) || !slices.Equal(got.PathPrepend, iflow.Path) {
		t.Errorf("its git pane runs %v on %v", got.Command, got.PathPrepend)
	}
	r.order[Workbench] = []string{"whisper", "shout"}
	if _, made, err := r.cli().Open(ctx, iflow, shown); err != nil || len(made) != 0 || !slices.Equal(r.order[Workbench], []string{"shout", "whisper"}) {
		t.Errorf("laid out again it made %v (%v), the tabs %v", made, err, r.order[Workbench])
	}
	if _, _, err := r.cli().Open(ctx, iflow, shown[1:]); err != nil || !slices.Equal(r.order[Workbench], []string{"whisper"}) {
		t.Errorf("with shout landed the tabs are %v (%v)", r.order[Workbench], err)
	}
}

// Two intents of one name, of two projects, are told apart on their tabs
// by their projects' names; an intent alone in its name is its name.
func TestIntentsOfOneNameAreToldApartByTheirProjects(t *testing.T) {
	t.Parallel()
	got := TabsOf([]Shown{{"/p", "/p/changes/a"}, {"/p", "/p/changes/b"}, {"/q", "/q/changes/b"}})
	if want := map[string]string{"/p/changes/a": "a", "/p/changes/b": "p/b", "/q/changes/b": "q/b"}; !maps.Equal(got, want) {
		t.Errorf("the tabs are %v", got)
	}
}

// An intent's tab is shown on every Rex app attached, each asked to
// select it, and on nothing else attached.
func TestAnIntentsTabIsShownOnEveryRexApp(t *testing.T) {
	t.Parallel()
	r := keepingTabs()
	ctx := context.Background()
	dir := change(t)
	if _, _, err := r.cli().Open(ctx, iflow, []Shown{{projectOf(dir), dir}}); err != nil {
		t.Fatal(err)
	}
	if err := r.cli().Show(ctx, "shout"); err != nil {
		t.Fatal(err)
	}
	want := "id-" + Workbench + "/shout"
	if r.selected["mac"] != want || r.selected["phone"] != want || r.selected["script"] != "" {
		t.Errorf("selected %v", r.selected)
	}
	if err := r.cli().Show(ctx, "nothing"); err == nil {
		t.Error("a tab the workbench lacks is shown")
	}
}

// The intents followed are laid out as the service names them, and each
// tab made is said.
func TestTheIntentsFollowedAreLaidOutAsTheyAreNamed(t *testing.T) {
	t.Parallel()
	dir := change(t)
	r := keepingTabs()
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	var said []string
	shown := func(context.Context) ([]Shown, error) { return []Shown{{projectOf(dir), dir}}, nil }
	if err := r.cli().Follow(ctx, iflow, shown, time.Millisecond, func(tab string) { said = append(said, tab) }); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(said, []string{"shout"}) {
		t.Errorf("said %v", said)
	}
}

// A project shows its changes still open — carried now, or stopped and
// waiting to be carried on — and not those landed or closed; a change
// named is shown alone; nothing named, every project's.
func TestAProjectShowsItsChangesStillOpen(t *testing.T) {
	t.Parallel()
	ps := []protocol.Project{{Path: "/p", Changes: []protocol.Change{
		{Dir: "/p/changes/a", State: protocol.Carried},
		{Dir: "/p/changes/b", State: protocol.Stopped},
		{Dir: "/p/changes/c", State: protocol.Landed},
		{Dir: "/p/changes/d", State: protocol.Closed},
	}}, {Path: "/q", Changes: []protocol.Change{{Dir: "/q/changes/e", State: protocol.Stopped}}}}
	for _, c := range []struct {
		where string
		want  []Shown
	}{
		{"/p", []Shown{{"/p", "/p/changes/a"}, {"/p", "/p/changes/b"}}},
		{"/p/changes/c", []Shown{{"/p", "/p/changes/c"}}},
		{"", []Shown{{"/p", "/p/changes/a"}, {"/p", "/p/changes/b"}, {"/q", "/q/changes/e"}}},
	} {
		if got, ok := Open(ps, c.where); !ok || !slices.Equal(got, c.want) {
			t.Errorf("at %q shown %v", c.where, got)
		}
	}
	if _, ok := Open(ps, "/r"); ok {
		t.Error("a folder of no project is shown")
	}
}

// A change named by its folder is known where a project of the service
// has it, and is not where none does.
func TestAChangeIsKnownByItsFolder(t *testing.T) {
	t.Parallel()
	ps := []protocol.Project{{Path: "/p", Changes: []protocol.Change{{Dir: "/p/changes/a"}}}}
	if c, err := Known(ps, "/p/changes/a"); err != nil || c.Dir != "/p/changes/a" {
		t.Errorf("a is %v (%v)", c.Dir, err)
	}
	if _, err := Known(ps, "/p/changes/z"); err == nil {
		t.Error("a folder of no change is known")
	}
}

// A pane's session is the one holding its block, as Rex tells a terminal
// only its block.
func TestAPanesSessionIsTheOneHoldingItsBlock(t *testing.T) {
	t.Parallel()
	r := keepingTabs()
	ctx := context.Background()
	dir := change(t)
	if _, _, err := r.cli().Open(ctx, iflow, []Shown{{projectOf(dir), dir}}); err != nil {
		t.Fatal(err)
	}
	if s, err := r.cli().Holding(ctx, "shout/0"); err != nil || s != "id-"+Workbench {
		t.Errorf("held by %q (%v)", s, err)
	}
	if _, err := r.cli().Holding(ctx, "nowhere"); err == nil {
		t.Error("a block of no session is held")
	}
}
