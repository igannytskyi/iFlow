package ui

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/igannytskyi/iflow"
	"github.com/igannytskyi/iflow/internal/estate"
	"github.com/igannytskyi/iflow/internal/flow"
	"github.com/igannytskyi/iflow/internal/method"
	"github.com/igannytskyi/iflow/internal/method/gate"
	"github.com/igannytskyi/iflow/internal/screen/home"
	"github.com/igannytskyi/iflow/internal/service"
)

// projectElsewhere is a copy of the greeting example, as a project of a
// service on another machine would be.
func projectElsewhere(t *testing.T) string {
	t.Helper()
	project := filepath.Join(t.TempDir(), "greeting")
	if err := os.CopyFS(project, os.DirFS(filepath.Join(gate.Home(), "examples", "greeting"))); err != nil {
		t.Fatal(err)
	}
	return project
}

// A window of a service on another machine shows the projects the service
// keeps, reading each one's changes from the copy it keeps of them, with
// the paths they have where the service is; it adds a project there, and
// draws the project as it draws one of its own.
func TestAWindowShowsTheProjectsOfAServiceElsewhere(t *testing.T) {
	config := t.TempDir()
	t.Setenv("HOME", config)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(config, ".config"))
	first := projectElsewhere(t)
	if err := home.Add(first); err != nil {
		t.Fatal(err)
	}

	m, err := method.Load(iflow.Texts)
	if err != nil {
		t.Fatal(err)
	}
	est := estate.NewLocal()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	dir, err := os.MkdirTemp("/tmp", "iflow-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	socket := filepath.Join(dir, "s.sock")
	l, err := service.Listen(ctx, socket)
	if err != nil {
		t.Fatal(err)
	}
	carried := flow.Config{Estate: est, Gate: gate.New(est), Person: "a test"}
	go func() {
		_ = service.New(ctx, service.Config{Maker: service.FlowMaker{Config: func() (flow.Config, string) { return carried, "" }},
			Gate: gate.New(est), Estate: est, Person: "a test",
			Projects: home.Projects, Keep: home.Add, Forget: home.Forget}).Serve(ctx, l)
	}()
	copies := t.TempDir()
	s := &settings{Widths: map[string]float32{}, path: filepath.Join(t.TempDir(), "desk.json")}
	u := newUI(ctx, Options{Model: m, Parallel: 2, Copies: copies, Connect: func(changed func(string)) (*service.Client, error) {
		return service.Dial(ctx, socket, "a test", changed)
	}}, s)
	u.post = func(context.Context, string, string, string) error { return nil }

	if u.cur == nil || u.cur.path != first || u.cur.kept == nil {
		t.Fatalf("the window does not show the service's project: %+v", u.cur)
	}
	waitFor(t, "the project's changes, copied", func() bool {
		u.intake()
		return u.cur.ws != nil && len(u.cur.ws.Changes) > 0
	})
	for _, c := range u.cur.ws.Changes {
		if !strings.HasPrefix(c.Change.Dir, filepath.Join(first, "changes")+string(filepath.Separator)) {
			t.Errorf("%s is read with the path %s, not the one it has where the service is", c.Name(), c.Change.Dir)
		}
	}
	if _, err := os.Stat(filepath.Join(copies, first, "changes")); err != nil {
		t.Errorf("the copy is not kept where the window was told: %v", err)
	}

	other := projectElsewhere(t)
	u.addRemote(other)
	waitFor(t, "the project added", func() bool {
		u.intake()
		return slices.ContainsFunc(u.projects, func(p *project) bool { return p.path == other })
	})
	if !slices.Contains(home.Projects(), other) {
		t.Errorf("the service does not keep the project added: %v", home.Projects())
	}

	pt := newPainter(t)
	u.select_(u.projects[0])
	pt.paint(u, "elsewhere")
}
