package rex

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/igannytskyi/iflow/internal/console"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// rexKeepingPanes is a rex program that keeps sessions, their tabs and the
// panes in each — each pane's label, what it runs and its share of the
// tab, halved as Rex halves it in a split — and every method called.
type rexKeepingPanes struct {
	sessions map[string]map[string][]keptPane // session → tab → panes
	called   []string
}

type keptPane struct {
	label   string
	command []string
	w, h    float64
}

func (r *rexKeepingPanes) cli() CLI {
	return CLI{call: func(_ context.Context, args []string, in []byte) ([]byte, error) {
		method := args[2]
		r.called = append(r.called, method)
		switch method {
		case "session.list":
			var out sessions
			for l := range r.sessions {
				out.Sessions = append(out.Sessions, struct {
					ID    string `json:"session_id"`
					Label string `json:"label"`
				}{l, l})
			}
			return json.Marshal(out)
		case "session.create":
			var a newSession
			_ = json.Unmarshal(in, &a)
			r.sessions[a.Label] = map[string][]keptPane{}
			return json.Marshal(sessionRef{Session: a.Label})
		case "session.view":
			var a sessionRef
			_ = json.Unmarshal(in, &a)
			var view sessionView
			for tab, ps := range r.sessions[a.Session] {
				l := layer{Kind: "tiled"}
				// Laid flat: what is read of a layout is its blocks' shares.
				var n node
				for i, p := range ps {
					leaf := node{Rect: [4]float64{0, 0, p.w, p.h}, Block: fmt.Sprint(i)}
					if i == 0 {
						n = leaf
						continue
					}
					n = node{Split: &struct {
						Before node `json:"before"`
						After  node `json:"after"`
					}{n, leaf}}
				}
				l.Layout = n
				for i, p := range ps {
					l.Blocks = append(l.Blocks, struct {
						ID    string `json:"block_id"`
						Label string `json:"label"`
					}{fmt.Sprint(i), p.label})
				}
				view.Windows = append(view.Windows, window{ID: tab, Label: tab, Layers: []layer{l}})
			}
			return json.Marshal(view)
		case "session.new_window":
			var a newWindow
			_ = json.Unmarshal(in, &a)
			r.sessions[a.Session][a.Label] = []keptPane{{a.Layout.Block.Label, a.Layout.Block.Options.Command, 1, 1}}
			return json.Marshal(map[string]string{"window_id": a.Label})
		case "session.new_split":
			var a newSplit
			_ = json.Unmarshal(in, &a)
			for tab, ps := range r.sessions[a.Session] {
				var i int
				if _, err := fmt.Sscan(a.Anchor, &i); err != nil || i >= len(ps) {
					continue
				}
				p := &ps[i]
				if a.Direction == "horizontal" {
					p.w /= 2
				} else {
					p.h /= 2
				}
				r.sessions[a.Session][tab] = append(ps, keptPane{a.Layout.Block.Label, a.Layout.Block.Options.Command, p.w, p.h})
				break
			}
		}
		return []byte("{}"), nil
	}}
}

// A task's tab holds its own pane first, then a pane for each who of its
// console, each following its file; a who shown already is not shown
// twice, and each new pane halves the largest there is, so that none is
// starved.
func TestEachWhoIsAPaneOfItsTasksTab(t *testing.T) {
	t.Parallel()
	r := &rexKeepingPanes{sessions: map[string]map[string][]keptPane{}}
	ctx := context.Background()
	s, err := r.cli().Session(ctx, "estate")
	if err != nil {
		t.Fatal(err)
	}
	file := func(who string) string { return "/c/console/" + console.Name(who) }
	whos := []string{"1 intent", "2 plan", "WU-001-01", "WU-001-02"}
	first := own("/bin/iflow", "/c")
	if added, err := r.cli().Show(ctx, s, "shout", first, whos, file); err != nil || !slices.Equal(added, whos) {
		t.Fatalf("added %v, %v", added, err)
	}
	if added, _ := r.cli().Show(ctx, s, "shout", first, whos, file); len(added) != 0 {
		t.Errorf("shown again: %v", added)
	}
	ps := r.sessions["estate"]["shout"]
	if len(ps) != 5 {
		t.Fatalf("the tab holds %d panes", len(ps))
	}
	if want := []string{"/bin/iflow", "rex", "--status", "/c"}; ps[0].label != statusPane || !slices.Equal(ps[0].command, want) {
		t.Errorf("the tab's first pane is %s running %q", ps[0].label, ps[0].command)
	}
	largest := 0.0
	for _, p := range ps {
		largest = max(largest, p.w*p.h)
	}
	for _, p := range ps[1:] {
		if want := []string{"tail", "-n", "+1", "-F", file(p.label)}; !slices.Equal(p.command, want) {
			t.Errorf("the %s pane runs %q", p.label, p.command)
		}
	}
	for _, p := range ps {
		if p.w*p.h < largest/2 {
			t.Errorf("the %s pane is starved: %v×%v beside %v", p.label, p.w, p.h, largest)
		}
	}
	if _, err := r.cli().Session(ctx, "estate"); err != nil || len(slices.DeleteFunc(slices.Clone(r.called), func(m string) bool { return m != "session.create" })) != 1 {
		t.Errorf("the project's session was made twice: %v", r.called)
	}
}

// The changes shown are each the service names, as it names them: their
// tabs made in the project's session, a pane for each who of their
// consoles.
func TestTheChangesNamedAreShownInTheProjectsSession(t *testing.T) {
	t.Parallel()
	change := filepath.Join(t.TempDir(), "estate", "changes", "shout")
	box := filepath.Join(change, artifact.ConsoleDir)
	if err := os.MkdirAll(box, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, who := range []string{"4 execution", "WU-001-01"} {
		if err := os.WriteFile(filepath.Join(box, console.Name(who)), []byte("said\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r := &rexKeepingPanes{sessions: map[string]map[string][]keptPane{}}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	var said []string
	shown := func(context.Context) ([]Shown, error) {
		return []Shown{{filepath.Dir(filepath.Dir(change)), change}}, nil
	}
	if err := r.cli().Follow(ctx, "/bin/iflow", shown, time.Millisecond, func(c, who string) { said = append(said, c+"/"+who) }); err != nil {
		t.Fatal(err)
	}
	if want := []string{"shout/4 execution", "shout/WU-001-01"}; !slices.Equal(said, want) {
		t.Errorf("shown %v, not %v", said, want)
	}
	if ps := r.sessions["estate"]["shout"]; len(ps) != 3 || ps[0].label != statusPane {
		t.Errorf("the change's tab holds %v", ps)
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
