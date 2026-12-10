package rex

import (
	"context"
	"encoding/json"
	"fmt"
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
}

func keepingTabs() *rexKeepingTabs {
	return &rexKeepingTabs{sessions: map[string]map[string]newWindow{}, order: map[string][]string{}, split: map[string][]string{}}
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

// A task is a session of its own, labelled with its project and its
// change: a tab for each area of its path, labelled with its number and
// its name, the first focused when asked; each tab holds its area's own
// pane, the specification's the chat beside it, the assurance's the
// checks, the landing's git where lazygit is; each unit's agent at work
// is a pane of the execution's tab. Opened again, it makes only what it
// lacks.
func TestATaskIsASessionOfItsOwnWithATabForEachArea(t *testing.T) {
	t.Parallel()
	dir := change(t, "5 assurance", "WU-001-01")
	r := keepingTabs()
	ctx := context.Background()
	session, made, err := r.cli().Open(ctx, "/bin/iflow", "/bin/lazygit", dir, true)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"1 spec", "2 plan", "3 admit", "4 execute", "5 assure", "6 land", "WU-001-01"}
	if session != "id-estate · shout" || !slices.Equal(made, want) {
		t.Fatalf("opened %s with %v, not %v", session, made, want)
	}
	tabs := r.sessions["estate · shout"]
	for label, panes := range map[string][]string{"1 spec": {"spec", PaneChat}, "2 plan": {"plan"}, "5 assure": {"assure", "checks"}, "6 land": {"land", "git"}} {
		if got := leaves(tabs[label].Layout); !slices.Equal(got, panes) {
			t.Errorf("the tab %s holds %v, not %v", label, got, panes)
		}
	}
	if !tabs["1 spec"].Focus || tabs["2 plan"].Focus {
		t.Error("the first tab is not the one focused")
	}
	if got := tabs["4 execute"].Layout.Block.Options.Command; !slices.Equal(got, []string{"/bin/iflow", "rex", "--pane", PaneArea, dir, "4"}) {
		t.Errorf("the execution's pane runs %v", got)
	}
	if got := tabs["5 assure"].Layout.Split.After.Block.Options.Command; !slices.Equal(got, []string{"/bin/iflow", "rex", "--pane", PaneWho, filepath.Join(dir, artifact.ConsoleDir, "5 assurance.log")}) {
		t.Errorf("the checks run %v", got)
	}
	if got := tabs["6 land"].Layout.Split.After.Block.Options; got.Cwd != projectOf(dir) || got.Command[0] != "/bin/lazygit" {
		t.Errorf("git is %+v", got)
	}
	if got := r.split["4 execute"]; !slices.Equal(got, []string{"WU-001-01"}) {
		t.Errorf("the execution's tab has %v split into it", got)
	}
	if err := os.WriteFile(filepath.Join(dir, artifact.ConsoleDir, console.Name("WU-001-02")), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, made, err := r.cli().Open(ctx, "/bin/iflow", "", dir, false); err != nil || !slices.Equal(made, []string{"WU-001-02"}) {
		t.Errorf("opened again, it made %v (%v)", made, err)
	}
}

// A new pane goes into the largest there is: beside it where it is wide,
// under it where it is tall.
func TestANewPaneGoesIntoTheLargest(t *testing.T) {
	t.Parallel()
	if id, d := beside([]pane{{id: "a", width: 1, height: 0.6}, {id: "b", width: 1, height: 0.4}}); id != "a" || d != "horizontal" {
		t.Errorf("into %s, %s", id, d)
	}
	if id, d := beside([]pane{{id: "a", width: 0.25, height: 1}}); id != "a" || d != "vertical" {
		t.Errorf("into a narrow one %s, %s", id, d)
	}
}

// The tasks followed are opened as the service names them, and each tab
// made is said.
func TestTheTasksFollowedAreOpenedAsTheyAreNamed(t *testing.T) {
	t.Parallel()
	dir := change(t, "WU-001-01")
	r := keepingTabs()
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	var said []string
	shown := func(context.Context) ([]Shown, error) { return []Shown{{projectOf(dir), dir}}, nil }
	if err := r.cli().Follow(ctx, "/bin/iflow", "", shown, time.Millisecond, func(c, tab string) { said = append(said, c+"/"+tab) }); err != nil {
		t.Fatal(err)
	}
	if want := []string{"shout/1 spec", "shout/2 plan", "shout/3 admit", "shout/4 execute", "shout/5 assure", "shout/6 land", "shout/WU-001-01"}; !slices.Equal(said, want) {
		t.Errorf("said %v, not %v", said, want)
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

// A session's task is the change of its project and its name, or of its
// name alone; two of one name are not told apart, and none is no task.
func TestASessionsTaskIsTheChangeOfItsName(t *testing.T) {
	t.Parallel()
	ps := []protocol.Project{
		{Path: "/p", Changes: []protocol.Change{{Dir: "/p/changes/a"}, {Dir: "/p/changes/b"}}},
		{Path: "/q", Changes: []protocol.Change{{Dir: "/q/changes/b"}}},
	}
	if c, err := Named(ps, "a"); err != nil || c.Dir != "/p/changes/a" {
		t.Errorf("a is %v (%v)", c.Dir, err)
	}
	if c, err := Named(ps, "q · b"); err != nil || c.Dir != "/q/changes/b" {
		t.Errorf("q · b is %v (%v)", c.Dir, err)
	}
	if _, err := Named(ps, "b"); err == nil {
		t.Error("two changes of one name were told apart")
	}
	if _, err := Named(ps, "z"); err == nil {
		t.Error("a name of no change is a task")
	}
}

// A pane's session is the one holding its block, as Rex tells a terminal
// only its block.
func TestAPanesSessionIsTheOneHoldingItsBlock(t *testing.T) {
	t.Parallel()
	r := keepingTabs()
	ctx := context.Background()
	if _, _, err := r.cli().Open(ctx, "/bin/iflow", "", change(t), false); err != nil {
		t.Fatal(err)
	}
	if s, err := r.cli().Holding(ctx, "2 plan/0"); err != nil || s != "id-estate · shout" {
		t.Errorf("held by %q (%v)", s, err)
	}
	if _, err := r.cli().Holding(ctx, "nowhere"); err == nil {
		t.Error("a block of no session is held")
	}
}

// The tabs of a task's areas are put back in the order of the path where
// Rex moved them, the others after them.
func TestATasksTabsAreKeptInTheOrderOfThePath(t *testing.T) {
	t.Parallel()
	r := keepingTabs()
	ctx := context.Background()
	if _, _, err := r.cli().Open(ctx, "/bin/iflow", "", change(t), false); err != nil {
		t.Fatal(err)
	}
	s := "estate · shout"
	r.order[s] = []string{"4 execute", "git", "5 assure", "6 land", "1 spec", "2 plan", "3 admit"}
	r.sessions[s]["git"] = newWindow{Layout: layout{Block: &block{Label: "git"}}}
	if err := r.cli().arrange(ctx, "id-"+s); err != nil {
		t.Fatal(err)
	}
	if want := []string{"1 spec", "2 plan", "3 admit", "4 execute", "5 assure", "6 land", "git"}; !slices.Equal(r.order[s], want) {
		t.Errorf("the tabs are %v", r.order[s])
	}
}
