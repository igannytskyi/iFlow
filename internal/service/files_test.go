package service

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/screen/home"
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
	if _, err := addProject(ctx, "", home.Add, protocol.AddParams{Path: folder}); err != nil {
		t.Fatal(err)
	}

	repo := filepath.Join(t.TempDir(), "greeting.git")
	if out, err := exec.Command("git", "init", "--quiet", "--bare", repo).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	projects := filepath.Join(t.TempDir(), "projects")
	p, err := addProject(ctx, projects, home.Add, protocol.AddParams{URL: repo})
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
	if _, err := addProject(ctx, projects, home.Add, protocol.AddParams{Path: "relative"}); !errors.As(err, &perr) {
		t.Errorf("a folder named by no absolute path was added: %v", err)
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
