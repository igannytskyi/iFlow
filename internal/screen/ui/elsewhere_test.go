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
	"github.com/igannytskyi/iflow/internal/service/protocol"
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
	u := newUI(ctx, Options{Model: m, Parallel: 2, Services: []Service{{Name: "iflow.example.dev", Copies: copies, Connect: func(changed func(string)) (*service.Client, error) {
		return service.Dial(ctx, socket, "a test", changed)
	}}}}, s)
	u.post = func(context.Context, string, string, string) error { return nil }
	// Registered after the copies' folder, this runs before it is taken
	// away: the copies are no longer written when it goes.
	t.Cleanup(func() { cancel(); u.watching.Wait() })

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

	// The + opens the menu, which asks the service for the repositories
	// its token reaches: this one holds none, and says so.
	u.choose(u.sites[0])
	if u.addingTo != u.sites[0] || u.addMode != addMenu {
		t.Fatalf("the + opened %v, mode %d", u.addingTo, u.addMode)
	}
	waitFor(t, "the service's answer about its repositories", func() bool {
		u.takeRepos()
		r := u.sites[0].repoList
		return r != nil && !u.sites[0].asking
	})
	if r := u.sites[0].repoList; !strings.Contains(r.err, "no GitHub token") {
		t.Errorf("a service with no token answered %+v", r)
	}
	u.choose(u.sites[0])
	if u.addingTo != nil {
		t.Error("the + again did not close the menu")
	}

	other := projectElsewhere(t)
	u.addBy(u.sites[0], protocol.AddParams{Path: other})
	waitFor(t, "the project added", func() bool {
		u.intake()
		return slices.ContainsFunc(u.projects, func(p *project) bool { return p.path == other })
	})
	if !slices.Contains(home.Projects(), other) {
		t.Errorf("the service does not keep the project added: %v", home.Projects())
	}

	pt := newPainter(t)
	u.openProject(u.projects[0])
	pt.paint(u, "elsewhere")
}

// serveAt runs a service at a socket of its own for the test, with cfg to
// carry runs with and keep for the projects it keeps; it is the window's
// to connect to, under name, its projects copied into copies where set.
func serveAt(t *testing.T, ctx context.Context, cfg flow.Config, keep bool, name, copies string) Service {
	t.Helper()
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
	c := service.Config{Maker: service.FlowMaker{Config: func() (flow.Config, string) { return cfg, "" }},
		Gate: cfg.Gate, Estate: cfg.Estate, Person: "a test"}
	if keep {
		c.Projects, c.Keep, c.Forget = home.Projects, home.Add, home.Forget
	}
	go func() { _ = service.New(ctx, c).Serve(ctx, l) }()
	return Service{Name: name, Copies: copies, Connect: func(changed func(string)) (*service.Client, error) {
		return service.Dial(ctx, socket, "a test", changed)
	}}
}

// A window speaks to this machine's service and a server's at once: each
// project is under the service it is at, this machine's first, and a run
// is its own service's — two services number their runs alike, and each
// run reaches its own project.
func TestAWindowShowsTheProjectsOfEachServiceItSpeaksTo(t *testing.T) {
	config := t.TempDir()
	t.Setenv("HOME", config)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(config, ".config"))
	far := projectElsewhere(t)
	if err := home.Add(far); err != nil {
		t.Fatal(err)
	}
	near := projectElsewhere(t)

	m, err := method.Load(iflow.Texts)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	carry := func() flow.Config {
		est := estate.NewLocal()
		return flow.Config{Model: cannedModel{}, Executor: cannedExecutor{}, Estate: est, Gate: gate.New(est), Person: "a test"}
	}
	here := serveAt(t, ctx, carry(), false, "this Mac", "")
	there := serveAt(t, ctx, carry(), true, "iflow.example.dev", t.TempDir())
	s := &settings{Widths: map[string]float32{}, path: filepath.Join(t.TempDir(), "desk.json")}
	u := newUI(ctx, Options{Model: m, Parallel: 2, Projects: []string{near}, Services: []Service{here, there}}, s)
	u.post = func(context.Context, string, string, string) error { return nil }
	t.Cleanup(func() { cancel(); u.watching.Wait() })

	if len(u.projects) != 2 {
		t.Fatalf("the window shows %d projects, want this machine's and the server's", len(u.projects))
	}
	if p := u.projects[0]; p.path != near || p.site != u.sites[0] || p.kept != nil {
		t.Errorf("the first project is %s at %s, want this machine's %s, read from its disk", p.path, p.site.Name, near)
	}
	if p := u.projects[1]; p.path != far || p.site != u.sites[1] || p.kept == nil {
		t.Errorf("the second project is %s at %s, want the server's %s, read from its copy", p.path, p.site.Name, far)
	}

	// Each service's first run is run-1.
	for _, p := range u.projects {
		if _, err := p.site.client().Start(ctx, protocol.StartParams{Project: p.path, Statement: "make it possible to shout"}); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, "each run found", func() bool {
		draw(u)
		return u.projects[0].run != nil && u.projects[1].run != nil
	})
	u.runsMu.Lock()
	for _, p := range u.projects {
		if u.runOf[runRef{p.site, "run-1"}] != p {
			t.Errorf("%s's run-1 is not held as %s's", p.site.Name, p.path)
		}
	}
	u.runsMu.Unlock()

	pt := newPainter(t)
	u.openProject(u.projects[0])
	pt.paint(u, "services")

	// The runs end before their projects' folders are removed.
	for _, p := range u.projects {
		p.run.Stop()
	}
	waitFor(t, "each run stopped", func() bool {
		return !u.projects[0].running() && !u.projects[1].running()
	})
}
