package github

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRepositoryIsReadFromEitherKindOfAddress(t *testing.T) {
	for _, c := range []struct {
		remote, owner, name string
		ok                  bool
	}{
		{"https://github.com/acme/tool.git", "acme", "tool", true},
		{"https://github.com/acme/tool", "acme", "tool", true},
		{"git@github.com:acme/tool.git", "acme", "tool", true},
		{"ssh://git@github.com/acme/tool.git", "acme", "tool", true},
		{"https://gitlab.com/acme/tool.git", "", "", false},
		{"/srv/git/tool.git", "", "", false},
		{"https://github.com/acme", "", "", false},
		{"https://github.com/acme/tool/extra", "", "", false},
	} {
		owner, name, ok := Repository(c.remote)
		if owner != c.owner || name != c.name || ok != c.ok {
			t.Errorf("Repository(%q) = %q, %q, %v; want %q, %q, %v", c.remote, owner, name, ok, c.owner, c.name, c.ok)
		}
	}
}

// git runs git in dir, failing the test where it fails.
func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// write writes body into name under dir.
func write(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// fixture is a repository whose origin is on GitHub as far as its address
// says, and a folder as far as git reaches it, with a.txt and b.txt on
// main; and an API that answers as GitHub's, opening every pull request
// it is asked for.
func fixture(t *testing.T) (c *Client, bare, repo string, asked *[]map[string]string) {
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	bare, repo = t.TempDir(), t.TempDir()
	git(t, bare, "init", "--quiet", "--bare", "--initial-branch=main")
	git(t, repo, "init", "--quiet", "--initial-branch=main")
	const origin = "https://github.com/acme/tool.git"
	git(t, repo, "remote", "add", "origin", origin)
	// The origin's address stays GitHub's; git reaches the folder instead.
	git(t, repo, "config", "url."+bare+".insteadOf", origin)
	write(t, repo, "a.txt", "one\n")
	write(t, repo, "b.txt", "one\n")
	git(t, repo, "add", ".")
	git(t, repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "--quiet", "-m", "first")
	git(t, repo, "push", "--quiet", "origin", "main")

	asked = &[]map[string]string{}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" {
			http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /user":
			w.Write([]byte(`{"id": 7, "login": "ada"}`))
		case "GET /user/repos":
			if r.URL.Query().Get("page") == "1" {
				w.Write([]byte(`[{"full_name": "acme/tool", "clone_url": "https://github.com/acme/tool.git", "private": true}]`))
				return
			}
			w.Write([]byte(`[]`))
		case "POST /repos/acme/tool/pulls":
			var a map[string]string
			_ = json.NewDecoder(r.Body).Decode(&a)
			*asked = append(*asked, a)
			w.WriteHeader(http.StatusCreated)
			w.Write([]byte(`{"html_url": "https://github.com/acme/tool/pull/` + a["head"] + `"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(api.Close)
	return &Client{Token: "secret", API: api.URL}, bare, repo, asked
}

// Two intents landed one after the other on one checkout are each
// committed on a branch of their own and offered apart: each pull request
// holds its own change alone, laid on origin's main, and the checkout is
// put back on main as it was. Main moves only by a merge: the change
// merged on GitHub is brought into it, the one closed unmerged never is.
func TestEachLandedChangeIsOfferedApart(t *testing.T) {
	c, bare, repo, asked := fixture(t)
	ctx := context.Background()
	if !c.Reaches(ctx, repo) {
		t.Fatal("an origin on GitHub is not reached")
	}
	offer := func(file, body, branch string) Offered {
		t.Helper()
		write(t, repo, file, body)
		commit, was, err := c.Commit(ctx, repo, branch, "why", "why", []string{file})
		if err != nil {
			t.Fatal(err)
		}
		if was != "main" {
			t.Fatalf("the checkout was on %q, not main", was)
		}
		if on := git(t, repo, "symbolic-ref", "--short", "HEAD"); on != branch {
			t.Fatalf("committed on %q, not the change's own %s", on, branch)
		}
		o, err := c.Offer(ctx, Change{Repo: repo, Commit: commit, Branch: branch, Base: was, Title: branch, Body: "why"})
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Switch(ctx, repo, was); err != nil {
			t.Fatal(err)
		}
		return o
	}
	write(t, repo, "stray.txt", "not landed\n")

	if o := offer("a.txt", "two\n", "iflow/a"); o.Stacked || o.URL != "https://github.com/acme/tool/pull/iflow/a" {
		t.Errorf("a was offered as %+v", o)
	}
	if o := offer("b.txt", "two\n", "iflow/b"); o.Stacked {
		t.Errorf("b, apart from a, was offered stacked: %+v", o)
	}
	if a := git(t, bare, "show", "iflow/b:a.txt"); a != "one" {
		t.Errorf("b's pull request holds a's change too: a.txt is %q", a)
	}
	if b := git(t, bare, "show", "iflow/b:b.txt"); b != "two" {
		t.Errorf("b's pull request lacks its own change: b.txt is %q", b)
	}
	for _, a := range *asked {
		if a["base"] != "main" {
			t.Errorf("a pull request into %q", a["base"])
		}
	}
	if who := git(t, bare, "log", "-1", "--format=%an <%ae>", "iflow/a"); who != "ada <7+ada@users.noreply.github.com>" {
		t.Errorf("committed as %q", who)
	}
	if main := git(t, bare, "log", "--format=%s", "main"); main != "first" {
		t.Errorf("origin's main moved: %q", main)
	}
	if main := git(t, repo, "log", "--format=%s", "main"); main != "first" {
		t.Errorf("the checkout's main moved before any merge: %q", main)
	}
	if st := git(t, repo, "status", "--porcelain"); st != "?? stray.txt" {
		t.Errorf("the checkout was left with %q", st)
	}
	if wt := git(t, repo, "worktree", "list", "--porcelain"); strings.Count(wt, "worktree ") != 1 {
		t.Errorf("a worktree was left behind:\n%s", wt)
	}

	// a is merged on GitHub, and someone else's change after it; b's pull
	// request is closed. Brought up to origin, the checkout takes a and
	// theirs, and holds nothing of b.
	git(t, bare, "update-ref", "refs/heads/main", "refs/heads/iflow/a")
	other := t.TempDir()
	git(t, other, "clone", "--quiet", bare, ".")
	write(t, other, "d.txt", "theirs\n")
	git(t, other, "add", "d.txt")
	git(t, other, "-c", "user.name=o", "-c", "user.email=o@o", "commit", "--quiet", "-m", "theirs")
	git(t, other, "push", "--quiet", "origin", "main")
	moved, err := c.Sync(ctx, repo)
	if err != nil || !moved {
		t.Fatalf("brought up to origin: moved %v, %v", moved, err)
	}
	if head, origin := git(t, repo, "rev-parse", "HEAD"), git(t, repo, "rev-parse", "origin/main"); head != origin {
		t.Errorf("the checkout is not origin's main: %s, %s", head, origin)
	}
	if b := git(t, repo, "show", "HEAD:b.txt"); b != "one" {
		t.Errorf("the closed change is under the checkout: b.txt is %q", b)
	}

	// A commit made on the checkout's main that origin does not hold — as
	// a landing made before landings had branches of their own — is under
	// a change on its own lines: that change is offered on it, and says so.
	write(t, repo, "a.txt", "local\n")
	git(t, repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "--quiet", "-am", "local")
	if o := offer("a.txt", "three\n", "iflow/c"); !o.Stacked {
		t.Errorf("c, which needs the local commit, was offered alone: %+v", o)
	}
	if !strings.Contains((*asked)[len(*asked)-1]["body"], "not merged yet") {
		t.Errorf("c's pull request does not say what it stands on: %q", (*asked)[len(*asked)-1]["body"])
	}

	write(t, repo, "b.txt", "uncommitted\n")
	if _, err := c.Sync(ctx, repo); err == nil || !strings.Contains(err.Error(), "not committed") {
		t.Errorf("a checkout with changes not committed was brought up: %v", err)
	}
}

// A repository named by its SSH address is reached over HTTPS, where the
// token is good, and its address is kept as it was named.
func TestAnSSHAddressIsReachedOverHTTPS(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	c := &Client{Token: "secret"}
	for _, remote := range []string{"git@github.com:acme/tool.git", "ssh://git@github.com/acme/tool.git"} {
		out, err := c.Git(context.Background(), t.TempDir(), "ls-remote", "--get-url", remote).Output()
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(string(out)); got != "https://github.com/acme/tool.git" {
			t.Errorf("%s is reached at %s", remote, got)
		}
	}
}

// The repositories the token reaches are listed, with where each is cloned
// from.
func TestTheRepositoriesTheTokenReachesAreListed(t *testing.T) {
	c, _, _, _ := fixture(t)
	got, err := c.Repositories(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Name != "acme/tool" || got[0].URL != "https://github.com/acme/tool.git" || !got[0].Private {
		t.Errorf("listed %+v", got)
	}
}

// A repository just made on GitHub holds no branch: there is nothing to
// bring the checkout up to, and the first landing becomes its branch.
func TestAnEmptyOriginTakesTheFirstLandingAsItsBranch(t *testing.T) {
	c, _, _, asked := fixture(t)
	bare, repo := t.TempDir(), t.TempDir()
	git(t, bare, "init", "--quiet", "--bare", "--initial-branch=main")
	git(t, repo, "init", "--quiet", "--initial-branch=main")
	const origin = "https://github.com/acme/new.git"
	git(t, repo, "remote", "add", "origin", origin)
	git(t, repo, "config", "url."+bare+".insteadOf", origin)
	ctx := context.Background()

	if moved, err := c.Sync(ctx, repo); err != nil || moved {
		t.Fatalf("an empty origin: moved %v, %v", moved, err)
	}
	write(t, repo, "a.txt", "one\n")
	commit, was, err := c.Commit(ctx, repo, "iflow/a", "first", "why", []string{"a.txt"})
	if err != nil || was != "" {
		t.Fatalf("committed on a repository with no commit yet: was on %q, %v", was, err)
	}
	o, err := c.Offer(ctx, Change{Repo: repo, Commit: commit, Branch: "iflow/a", Title: "first", Body: "why"})
	if err != nil {
		t.Fatal(err)
	}
	if !o.First || o.URL != "https://github.com/acme/new/tree/main" {
		t.Fatalf("offered %+v", o)
	}
	if got := git(t, bare, "rev-parse", "main"); got != commit {
		t.Fatalf("origin's main is %s, not the commit %s", got, commit)
	}
	if len(*asked) != 0 {
		t.Fatalf("a pull request was asked for: %v", *asked)
	}
	if moved, err := c.Sync(ctx, repo); err != nil || moved {
		t.Fatalf("after the first landing: moved %v, %v", moved, err)
	}
}
