package worktree

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// repository is a repository with one commit, holding a.txt.
func repository(t *testing.T) string {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	repo := t.TempDir()
	run(t, repo, "init", "--quiet", "--initial-branch=main")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, repo, "add", ".")
	run(t, repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "--quiet", "-m", "first")
	return repo
}

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// An intent's worktree is made outside its repository, on its own branch,
// at the commit the repository stands on; opened again it is the same;
// what is written in it leaves the repository's own checkout as it was;
// it is not removed while it holds work, and is once it does not, its
// branch kept.
func TestAnIntentsWorktreeIsItsOwnAndKeptWhileItHoldsWork(t *testing.T) {
	repo := repository(t)
	ctx := context.Background()
	if !Versioned(ctx, repo) || Versioned(ctx, t.TempDir()) {
		t.Fatal("a repository with a commit is not told from a folder")
	}
	tr := Of(t.TempDir(), repo, "shout")
	if tr.Branch != "iflow/shout" || strings.HasPrefix(tr.Dir, repo) {
		t.Fatalf("the worktree is %+v", tr)
	}
	if err := tr.Open(ctx); err != nil {
		t.Fatal(err)
	}
	if err := tr.Open(ctx); err != nil {
		t.Fatalf("opened again: %v", err)
	}
	if got := run(t, tr.Dir, "branch", "--show-current"); got != "iflow/shout" {
		t.Errorf("the worktree is on %q", got)
	}
	if err := os.WriteFile(filepath.Join(tr.Dir, "a.txt"), []byte("shouted\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if a, r, err := tr.Size(ctx); err != nil || a != 1 || r != 1 {
		t.Errorf("the worktree adds %d and removes %d (%v), not 1 and 1", a, r, err)
	}
	if run(t, repo, "status", "--porcelain") != "" {
		t.Error("the repository's own checkout changed")
	}
	if err := tr.Remove(ctx); err == nil {
		t.Fatal("a worktree holding work was removed")
	}
	head := run(t, repo, "rev-parse", "HEAD")
	if err := os.WriteFile(filepath.Join(tr.Dir, "new.txt"), []byte("one\ntwo"), 0o644); err != nil {
		t.Fatal(err)
	}
	if a, _, _ := tr.Size(ctx); a != 3 {
		t.Errorf("a new file of two lines beside one changed adds %d", a)
	}
	if err := os.WriteFile(filepath.Join(tr.Dir, "empty.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := tr.Reset(ctx, head); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(tr.Dir, "a.txt")); string(b) != "a\n" {
		t.Errorf("reset, a.txt holds %q", b)
	}
	if _, err := os.Stat(filepath.Join(tr.Dir, "new.txt")); err == nil {
		t.Error("reset, a new file is left")
	}
	if err := tr.Remove(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(tr.Dir); err == nil {
		t.Error("the worktree is left")
	}
	if run(t, repo, "branch", "--list", "iflow/shout") == "" {
		t.Error("its branch went with it")
	}
	if err := tr.Open(ctx); err != nil {
		t.Fatalf("made again where its branch was left: %v", err)
	}
}
