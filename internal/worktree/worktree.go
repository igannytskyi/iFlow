// Package worktree keeps the git worktree each intent is worked in: a
// checkout of its own, on a branch of its own, outside the repository, so
// that intents on one repository never block one another and what an
// intent's agents write is seen, file by file, as they write it. Nothing
// is committed in it before its landing; it is removed only when nothing
// in it would be lost. Every git command that writes what the worktrees of
// one repository share goes one at a time.
package worktree

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// Tree is the worktree of one intent.
type Tree struct {
	// Repo is the repository it is of; Dir the worktree's folder.
	Repo, Dir string
	// Branch is the intent's own: iflow/<slug>.
	Branch string
}

// Root is where the worktrees of every repository are kept: outside each,
// in the user's cache, so that no repository's status shows them.
func Root() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("no folder is found to keep worktrees in: %w", err)
	}
	return filepath.Join(cache, "iflow", "worktrees"), nil
}

// Of is the worktree of the intent slug of the repository in repo, under
// root: a folder named for the repository and where it lies, then for the
// intent. It is not made.
func Of(root, repo, slug string) Tree {
	abs, err := filepath.Abs(repo)
	if err != nil {
		abs = repo
	}
	sum := sha256.Sum256([]byte(abs))
	return Tree{Repo: repo, Dir: filepath.Join(root, filepath.Base(abs)+"-"+hex.EncodeToString(sum[:4]), slug), Branch: "iflow/" + slug}
}

// Versioned says whether repo is a repository with a commit to start a
// worktree from.
func Versioned(ctx context.Context, repo string) bool {
	_, err := git(ctx, repo, "rev-parse", "--verify", "--quiet", "HEAD")
	return err == nil
}

// Open makes the worktree where it is not there yet, its branch started
// at the commit repo stands on — anew where the branch was left by an
// earlier carrying of the intent, as a change carried again starts anew —
// and gives it as it is where it is.
func (t Tree) Open(ctx context.Context) error {
	unlock := lock(ctx, t.Repo)
	defer unlock()
	if t.registered(ctx) {
		if _, err := os.Stat(t.Dir); err == nil {
			// Taken off its branch by hand, it is put back on it, what it
			// holds kept.
			if _, err := git(ctx, t.Dir, "switch", "--quiet", "--force-create", t.Branch); err != nil {
				return fmt.Errorf("the intent's worktree could not be put on %s: %w", t.Branch, err)
			}
			return nil
		}
	}
	// A worktree whose folder is gone is forgotten before it is made again.
	if _, err := git(ctx, t.Repo, "worktree", "prune"); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(t.Dir), 0o755); err != nil {
		return err
	}
	if _, err := git(ctx, t.Repo, "worktree", "add", "--quiet", "-B", t.Branch, t.Dir, "HEAD"); err != nil {
		return fmt.Errorf("the intent's worktree could not be made: %w", err)
	}
	return t.include(ctx)
}

// IncludeFile names, at the root of a repository and as .gitignore does,
// the files it does not version that its worktrees need all the same: a
// person's own settings, what its tests read. Only what is ignored is
// taken: what is merely new is the person's work, not the ground of an
// intent.
const IncludeFile = ".worktreeinclude"

// include copies into the worktree what the repository's IncludeFile names,
// as its checkout holds it.
func (t Tree) include(ctx context.Context) error {
	list := filepath.Join(real(t.Repo), IncludeFile)
	if abs, err := filepath.Abs(list); err == nil {
		list = abs
	}
	if _, err := os.Stat(list); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	named, err := git(ctx, t.Repo, "ls-files", "--others", "--ignored", "-z", "--exclude-from="+list)
	if err != nil {
		return fmt.Errorf("what %s names could not be read: %w", IncludeFile, err)
	}
	ignored, err := git(ctx, t.Repo, "ls-files", "--others", "--ignored", "-z", "--exclude-standard")
	if err != nil {
		return fmt.Errorf("what the repository ignores could not be read: %w", err)
	}
	isIgnored := map[string]bool{}
	for _, rel := range strings.Split(ignored, "\x00") {
		isIgnored[rel] = true
	}
	for _, rel := range strings.Split(named, "\x00") {
		if rel == "" || !isIgnored[rel] {
			continue
		}
		if err := copyFile(filepath.Join(t.Repo, rel), filepath.Join(t.Dir, rel)); err != nil {
			return fmt.Errorf("%s, which %s names, could not be put in the worktree: %w", rel, IncludeFile, err)
		}
	}
	return nil
}

// copyFile copies a regular file with its permissions; anything else is
// left where it is.
func copyFile(src, dst string) error {
	st, err := os.Lstat(src)
	if err != nil || !st.Mode().IsRegular() {
		return err
	}
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return os.WriteFile(dst, b, st.Mode().Perm())
}

// registered says whether the repository knows the worktree.
func (t Tree) registered(ctx context.Context) bool {
	out, err := git(ctx, t.Repo, "worktree", "list", "--porcelain")
	if err != nil {
		return false
	}
	want := "worktree " + real(t.Dir)
	for _, l := range strings.Split(out, "\n") {
		if l == want || l == "worktree "+t.Dir {
			return true
		}
	}
	return false
}

// real is p with its links resolved, where it can be.
func real(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// Reset puts the worktree at commit, its branch with it, every file as
// that commit holds it and nothing beside them but what IncludeFile names,
// what is ignored with the rest: the same ground for every unit carried on
// it, before its candidates are laid over it.
func (t Tree) Reset(ctx context.Context, commit string) error {
	unlock := lock(ctx, t.Repo)
	defer unlock()
	if _, err := git(ctx, t.Dir, "reset", "--quiet", "--hard", commit); err != nil {
		return fmt.Errorf("the intent's worktree could not be put at %s: %w", commit, err)
	}
	if _, err := git(ctx, t.Dir, "clean", "--quiet", "-d", "-x", "--force"); err != nil {
		return fmt.Errorf("the intent's worktree could not be cleared: %w", err)
	}
	return t.include(ctx)
}

// HeadOf is the commit the checkout in dir stands on.
func HeadOf(ctx context.Context, dir string) (string, error) {
	return git(ctx, dir, "rev-parse", "--verify", "HEAD")
}

// Clean says whether nothing in the worktree would be lost by removing
// it: no file changed or new. What is committed stays on its branch,
// which removing the worktree keeps.
func (t Tree) Clean(ctx context.Context) (bool, error) {
	status, err := git(ctx, t.Dir, "status", "--porcelain")
	if err != nil {
		return false, err
	}
	return status == "", nil
}

// Remove removes the worktree, where nothing in it would be lost; its
// branch is kept, for its pull request. One with work in it is left, and
// said.
func (t Tree) Remove(ctx context.Context) error {
	if !t.registered(ctx) {
		return nil
	}
	clean, err := t.Clean(ctx)
	if err != nil {
		return err
	}
	if !clean {
		return fmt.Errorf("the worktree %s holds work that would be lost, and is kept", t.Dir)
	}
	unlock := lock(ctx, t.Repo)
	defer unlock()
	if _, err := git(ctx, t.Repo, "worktree", "remove", t.Dir); err != nil {
		return fmt.Errorf("the worktree %s could not be removed: %w", t.Dir, err)
	}
	return nil
}

// Size is how many lines the worktree adds and removes against the commit
// it stands on, a new file counted whole; a binary file counts none.
func (t Tree) Size(ctx context.Context) (added, removed int, err error) {
	stat, err := git(ctx, t.Dir, "diff", "--numstat", "HEAD")
	if err != nil {
		return 0, 0, err
	}
	for _, l := range strings.Split(stat, "\n") {
		f := strings.Fields(l)
		if len(f) < 3 {
			continue
		}
		a, errA := strconv.Atoi(f[0])
		r, errR := strconv.Atoi(f[1])
		if errA == nil && errR == nil {
			added, removed = added+a, removed+r
		}
	}
	others, err := git(ctx, t.Dir, "ls-files", "--others", "--exclude-standard")
	if err != nil {
		return 0, 0, err
	}
	for _, rel := range strings.Split(others, "\n") {
		if rel == "" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(t.Dir, rel))
		if err != nil || bytes.IndexByte(b, 0) >= 0 {
			continue
		}
		added += bytes.Count(b, []byte("\n"))
		if len(b) > 0 && b[len(b)-1] != '\n' {
			added++
		}
	}
	return added, removed, nil
}

// Diff is what the worktree changes against the commit it stands on, a new
// file whole, as git writes a diff; nothing of it is written to do so.
func (t Tree) Diff(ctx context.Context) (string, error) {
	diff, err := git(ctx, t.Dir, "diff", "HEAD")
	if err != nil {
		return "", err
	}
	others, err := git(ctx, t.Dir, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return "", err
	}
	all := []string{diff}
	for _, rel := range strings.Split(others, "\x00") {
		if rel == "" {
			continue
		}
		// Files that differ are git's exit 1 here, and what is asked for.
		out, err := exec.CommandContext(ctx, "git", "-C", t.Dir, "diff", "--no-index", "--", os.DevNull, rel).Output()
		var exit *exec.ExitError
		if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) {
			return "", fmt.Errorf("%s could not be read as a diff: %w", rel, err)
		}
		all = append(all, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(strings.Join(all, "\n")), nil
}

// Exists says whether the worktree's folder is there.
func (t Tree) Exists() bool {
	st, err := os.Stat(t.Dir)
	return err == nil && st.IsDir()
}

// locks are the repositories whose shared git is being written, by the
// folder of what their worktrees share.
var (
	mu    sync.Mutex
	locks = map[string]*sync.Mutex{}
)

// lock holds the repository in repo for one writer, and gives what lets
// it go.
func lock(ctx context.Context, repo string) func() {
	key, err := git(ctx, repo, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		key = repo
	}
	mu.Lock()
	l, ok := locks[key]
	if !ok {
		l = &sync.Mutex{}
		locks[key] = l
	}
	mu.Unlock()
	l.Lock()
	return l.Unlock
}

// git is what git, run in dir, writes, trimmed; or what it says went wrong.
func git(ctx context.Context, dir string, args ...string) (string, error) {
	var out, errb bytes.Buffer
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		if s := strings.TrimSpace(errb.String()); s != "" {
			return "", errors.New(s)
		}
		return "", err
	}
	return strings.TrimSpace(out.String()), nil
}
