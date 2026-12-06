package service

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/igannytskyi/iflow/internal/github"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/screen/home"
	"github.com/igannytskyi/iflow/internal/screen/workspace"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// exampleProject is a copy of the greeting example, whose changes a screen
// elsewhere would read.
func exampleProject(t *testing.T) string {
	t.Helper()
	project := t.TempDir()
	src, err := filepath.Abs(filepath.Join("..", "..", "examples", "greeting"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(project, os.DirFS(src)); err != nil {
		t.Fatal(err)
	}
	return project
}

// A screen elsewhere is told every file of a project's changes but what it
// asks about instead — the candidates, the baseline — and told nothing
// more while they stand as they did.
func TestAProjectsChangesAreListedForACopy(t *testing.T) {
	project := exampleProject(t)
	files, err := projectFiles(protocol.FilesParams{Project: project})
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, f := range files.Files {
		paths = append(paths, f.Path)
	}
	if !slices.Contains(paths, "greet-the-world/01-specification.json") || !slices.Contains(paths, "decisions.md") {
		t.Fatalf("the listing misses the documents: %v", paths)
	}
	for _, p := range paths {
		for _, skip := range []string{"/" + artifact.CandidatesDir + "/", "/" + artifact.BaselineDir + "/"} {
			if strings.Contains("/"+p, skip) {
				t.Errorf("%s is listed, which is asked about rather than copied", p)
			}
		}
	}
	again, err := projectFiles(protocol.FilesParams{Project: project, Known: files.Signature})
	if err != nil || !again.Unchanged || len(again.Files) != 0 {
		t.Fatalf("files standing as they did are listed again: %+v %v", again, err)
	}
	if err := os.WriteFile(filepath.Join(project, "changes", "decisions.md"), []byte("moved\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	moved, err := projectFiles(protocol.FilesParams{Project: project, Known: files.Signature})
	if err != nil || moved.Unchanged || moved.Signature == files.Signature {
		t.Fatalf("a file moved is not told: %+v %v", moved, err)
	}

	got, err := readFiles(protocol.ReadParams{Project: project, Paths: []string{"decisions.md", "gone.md"}})
	if err != nil || len(got) != 1 || string(got[0].Data) != "moved\n" {
		t.Fatalf("the files read are %+v %v", got, err)
	}
	if _, err := readFiles(protocol.ReadParams{Project: project, Paths: []string{"../go.mod"}}); err == nil {
		t.Error("a file outside the changes folder was read")
	}
	if _, err := projectFiles(protocol.FilesParams{Project: "relative"}); err == nil {
		t.Error("a project named by no absolute path was listed")
	}
}

// A project is added on the service's machine: a folder there, or a
// repository cloned into the projects folder; either is kept among the
// person's projects.
func TestAProjectIsAddedByItsFolderOrItsRepository(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(os.Getenv("HOME"), ".config"))
	ctx := context.Background()
	folder := exampleProject(t)
	if _, err := addProject(ctx, "", nil, home.Add, protocol.AddParams{Path: folder}); err != nil {
		t.Fatal(err)
	}

	repo := filepath.Join(t.TempDir(), "greeting.git")
	if out, err := exec.Command("git", "init", "--quiet", "--bare", repo).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	projects := filepath.Join(t.TempDir(), "projects")
	p, err := addProject(ctx, projects, nil, home.Add, protocol.AddParams{URL: repo})
	if err != nil {
		t.Fatal(err)
	}
	if p.Path != filepath.Join(projects, "greeting") {
		t.Fatalf("the repository was cloned to %s", p.Path)
	}
	if kept := home.Projects(); !slices.Equal(kept, []string{folder, p.Path}) {
		t.Fatalf("the projects kept are %v", kept)
	}
	if err := home.Forget(folder); err != nil || slices.Contains(home.Projects(), folder) {
		t.Fatalf("a project forgotten is kept still: %v", err)
	}
	var perr *protocol.Error
	if _, err := addProject(ctx, projects, nil, home.Add, protocol.AddParams{Path: "relative"}); !errors.As(err, &perr) {
		t.Errorf("a folder named by no absolute path was added: %v", err)
	}

	// A new project is made under its name, an empty repository on main.
	made, err := addProject(ctx, projects, nil, home.Add, protocol.AddParams{New: "construct"})
	if err != nil {
		t.Fatal(err)
	}
	if made.Path != filepath.Join(projects, "construct") || !slices.Contains(home.Projects(), made.Path) {
		t.Fatalf("made %+v, kept %v", made, home.Projects())
	}
	if out, err := exec.Command("git", "-C", made.Path, "symbolic-ref", "--short", "HEAD").Output(); err != nil || strings.TrimSpace(string(out)) != "main" {
		t.Errorf("the new project is no repository on main: %q, %v", out, err)
	}
	for _, name := range []string{"construct", "a/b", "..", ".hidden", ""} {
		if _, err := addProject(ctx, projects, nil, home.Add, protocol.AddParams{New: name}); err == nil {
			t.Errorf("a new project named %q was made", name)
		}
	}
	if _, err := addProject(ctx, projects, nil, home.Add, protocol.AddParams{New: "x", URL: repo}); !errors.As(err, &perr) {
		t.Errorf("a new project and a repository at once were taken: %v", err)
	}
}

func TestARepositorysNameIsItsLastPart(t *testing.T) {
	for raw, want := range map[string]string{
		"https://github.com/owner/tool.git": "tool",
		"git@github.com:owner/tool.git":     "tool",
		"/srv/git/tool":                     "tool",
		"https://github.com/owner/tool/":    "tool",
	} {
		if got, err := repoName(raw); err != nil || got != want {
			t.Errorf("repoName(%q) = %q, %v", raw, got, err)
		}
	}
	if _, err := repoName("https://github.com/"); err == nil {
		t.Error("a URL naming no repository was taken")
	}
}

// A screen elsewhere keeps a copy of a project's changes through the
// service, reads from it what a screen here reads from the disk, and sees
// what moves there.
func TestACopyOfAProjectsChangesIsKeptThroughTheService(t *testing.T) {
	c, _, _ := serve(t)
	ctx := context.Background()
	project := exampleProject(t)
	kept := &workspace.Kept{Project: project, Within: artifact.Copy{From: "/", To: t.TempDir()}}
	if moved, err := kept.Sync(ctx, c); err != nil || !moved {
		t.Fatalf("the first sync moved %v: %v", moved, err)
	}
	here, err := workspace.Open(nil, filepath.Join(project, "changes"))
	if err != nil {
		t.Fatal(err)
	}
	there, err := workspace.OpenFrom(kept.Within, nil, filepath.Join(project, "changes"))
	if err != nil {
		t.Fatal(err)
	}
	if len(there.Changes) != len(here.Changes) || len(here.Changes) == 0 {
		t.Fatalf("the copy holds %d changes, the disk %d", len(there.Changes), len(here.Changes))
	}
	for i := range here.Changes {
		h, c := here.Changes[i], there.Changes[i]
		if c.Change.Dir != h.Change.Dir || len(c.Items) != len(h.Items) {
			t.Errorf("%s is not in the copy as it is on the disk", h.Name())
		}
		hs, _ := os.Stat(h.Change.Dir)
		cs, _ := kept.Within.Stat(c.Change.Dir)
		if hs == nil || cs == nil || !cs.ModTime().Equal(hs.ModTime()) {
			t.Errorf("%s's folder has not the time it has where it is", h.Name())
		}
	}
	if moved, err := kept.Sync(ctx, c); err != nil || moved {
		t.Fatalf("a sync with nothing moved moved %v: %v", moved, err)
	}

	// A file moved there is moved in the copy; a change gone there is gone.
	decisions := filepath.Join(project, "changes", artifact.DecisionsFile)
	if err := os.WriteFile(decisions, []byte("- kept\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gone := here.Changes[0].Change.Dir
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}
	if moved, err := kept.Sync(ctx, c); err != nil || !moved {
		t.Fatalf("the sync after a move moved %v: %v", moved, err)
	}
	if b, err := kept.Within.ReadFile(decisions); err != nil || string(b) != "- kept\n" {
		t.Errorf("the copy holds %q of the decisions: %v", b, err)
	}
	if _, err := kept.Within.Stat(gone); err == nil {
		t.Error("a change gone where it is is in the copy still")
	}
}

// The repositories a token reaches are offered each with the folder it is
// cloned into, and marked where that is among the person's projects; a
// service with no token says what would give it one.
func TestTheRepositoriesTheTokenReachesAreOffered(t *testing.T) {
	if _, err := repositories(context.Background(), nil, "/p", nil); err == nil || !strings.Contains(err.Error(), "server:keys") {
		t.Errorf("a service with no token answered %v", err)
	}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"full_name": "acme/tool", "clone_url": "https://github.com/acme/tool.git"}, {"full_name": "acme/other", "clone_url": "https://github.com/acme/other.git", "private": true}]`))
	}))
	defer api.Close()
	got, err := repositories(context.Background(), &github.Client{Token: "t", API: api.URL}, "/p", func() []string { return []string{"/p/tool"} })
	if err != nil {
		t.Fatal(err)
	}
	want := []protocol.Repository{
		{Name: "acme/tool", URL: "https://github.com/acme/tool.git", Path: "/p/tool", Added: true},
		{Name: "acme/other", URL: "https://github.com/acme/other.git", Path: "/p/other", Private: true},
	}
	if !slices.Equal(got, want) {
		t.Errorf("offered %+v", got)
	}
}
