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
	before := run(t, tr.Dir, "status", "--porcelain")
	if d, err := tr.Diff(ctx); err != nil || !strings.Contains(d, "+shouted") || !strings.Contains(d, "-a") || !strings.Contains(d, "+two") || !strings.Contains(d, "new.txt") {
		t.Errorf("its diff (%v):\n%s", err, d)
	}
	if after := run(t, tr.Dir, "status", "--porcelain"); after != before {
		t.Errorf("read as a diff, it stands as\n%s\nnot as\n%s", after, before)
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

// A worktree holds what the repository's IncludeFile names of what it
// ignores, as its checkout holds it, when it is made and each time it is
// put back; what is ignored and not named, and what is named and only
// new, stays the checkout's. None of it is the intent's work.
func TestAWorktreeHoldsTheIgnoredFilesItsRepositoryNames(t *testing.T) {
	repo := repository(t)
	ctx := context.Background()
	for name, text := range map[string]string{
		".gitignore": "*.local\n/build/\n", IncludeFile: "# what the tests read\nconf/*.local\nnew.txt\n",
		"conf/app.local": "port 1\n", "other.local": "x\n", "build/out": "x\n", "new.txt": "x\n",
	} {
		p := filepath.Join(repo, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	tr := Of(t.TempDir(), repo, "shout")
	if err := tr.Open(ctx); err != nil {
		t.Fatal(err)
	}
	held := func(when string) {
		t.Helper()
		if b, _ := os.ReadFile(filepath.Join(tr.Dir, "conf", "app.local")); string(b) != "port 1\n" {
			t.Errorf("%s, the file named is %q", when, b)
		}
		for _, rel := range []string{"other.local", "build/out", "new.txt"} {
			if _, err := os.Stat(filepath.Join(tr.Dir, rel)); err == nil {
				t.Errorf("%s, it holds %s", when, rel)
			}
		}
	}
	held("made")
	if err := os.WriteFile(filepath.Join(tr.Dir, "conf", "app.local"), []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	run(t, repo, "add", ".gitignore")
	run(t, repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "--quiet", "-m", "ignores")
	if err := tr.Reset(ctx, run(t, repo, "rev-parse", "HEAD")); err != nil {
		t.Fatal(err)
	}
	held("put back")
	if clean, err := tr.Clean(ctx); err != nil || !clean {
		t.Errorf("what it was given counts as work (%v)", err)
	}
	if err := tr.Remove(ctx); err != nil {
		t.Errorf("it could not be removed: %v", err)
	}
}
