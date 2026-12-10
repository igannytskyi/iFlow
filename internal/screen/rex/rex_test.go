package rex

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/igannytskyi/iflow/internal/console"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// rexKeepingTabs is a rex program that keeps sessions and the tabs of
// each, by their labels, with the layout each was made with and whether
// it was made focused.
type rexKeepingTabs struct {
	sessions map[string]map[string]newWindow // session → tab → how it was made
	order    map[string][]string             // session → its tabs, as made
}

func keepingTabs() *rexKeepingTabs {
	return &rexKeepingTabs{sessions: map[string]map[string]newWindow{}, order: map[string][]string{}}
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
				view.Windows = append(view.Windows, struct {
					Label string `json:"label"`
				}{l})
			}
			return json.Marshal(view)
		case "session.new_window":
			var a newWindow
			_ = json.Unmarshal(in, &a)
			s := a.Session[3:]
			r.sessions[s][a.Label] = a
			r.order[s] = append(r.order[s], a.Label)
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

// A task is a session of its own, labelled with its change's name: its
// own tab first — the chat beside the phases over the costs, focused when
// asked — then its documents, its diff, a tab for each who of its console
// and git where lazygit is; opened again, it makes only what it lacks.
func TestATaskIsASessionOfItsOwnWithATabForEachWho(t *testing.T) {
	t.Parallel()
	dir := change(t, "5 assurance", "WU-001-01")
	r := keepingTabs()
	ctx := context.Background()
	session, made, err := r.cli().Open(ctx, "/bin/iflow", "/bin/lazygit", dir, true)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"task", "spec", "diff", "assurance", "WU-001-01", "git"}
	if session != "id-shout" || !slices.Equal(made, want) {
		t.Fatalf("opened %s with %v, not %v", session, made, want)
	}
	tabs := r.sessions["shout"]
	task := tabs["task"]
	if !task.Focus || task.Layout.Split == nil || task.Layout.Split.Before.Block.Label != PaneChat ||
		task.Layout.Split.After.Split.Before.Block.Label != PanePhases || task.Layout.Split.After.Split.After.Block.Label != PaneCosts {
		t.Errorf("the task's own tab is %+v", task)
	}
	if got := tabs["assurance"].Layout.Block.Options.Command; !slices.Equal(got, []string{"/bin/iflow", "rex", "--pane", PaneWho, filepath.Join(dir, artifact.ConsoleDir, "5 assurance.log")}) || tabs["assurance"].Focus {
		t.Errorf("the tab of the assurance runs %v", got)
	}
	if got := tabs["git"].Layout.Block.Options; got.Cwd != projectOf(dir) || got.Command[0] != "/bin/lazygit" {
		t.Errorf("the git tab is %+v", got)
	}
	if err := os.WriteFile(filepath.Join(dir, artifact.ConsoleDir, console.Name("WU-001-02")), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, made, err := r.cli().Open(ctx, "/bin/iflow", "", dir, false); err != nil || !slices.Equal(made, []string{"WU-001-02"}) {
		t.Errorf("opened again, it made %v (%v)", made, err)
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
	if want := []string{"shout/task", "shout/spec", "shout/diff", "shout/WU-001-01"}; !slices.Equal(said, want) {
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

// A session's task is the change of its name; two of one name are not
// told apart, and none is no task.
func TestASessionsTaskIsTheChangeOfItsName(t *testing.T) {
	t.Parallel()
	ps := []protocol.Project{
		{Path: "/p", Changes: []protocol.Change{{Dir: "/p/changes/a"}, {Dir: "/p/changes/b"}}},
		{Path: "/q", Changes: []protocol.Change{{Dir: "/q/changes/b"}}},
	}
	if c, err := Named(ps, "a"); err != nil || c.Dir != "/p/changes/a" {
		t.Errorf("a is %v (%v)", c.Dir, err)
	}
	if _, err := Named(ps, "b"); err == nil {
		t.Error("two changes of one name were told apart")
	}
	if _, err := Named(ps, "z"); err == nil {
		t.Error("a name of no change is a task")
	}
}

// A who's tab is labelled with a unit's id as it is, and an area's name
// without its number.
func TestAWhosTabIsLabelledWithoutItsAreasNumber(t *testing.T) {
	t.Parallel()
	for who, want := range map[string]string{"5 assurance": "assurance", "WU-001-01": "WU-001-01", "iflow": "iflow"} {
		if got := WhoTab(who); got != want {
			t.Errorf("%q is labelled %q, not %q", who, got, want)
		}
	}
}
