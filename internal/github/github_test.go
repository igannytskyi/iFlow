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

func TestALandedChangeIsPushedToItsOwnBranchAndOffered(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	bare, repo := t.TempDir(), t.TempDir()
	git(t, bare, "init", "--quiet", "--bare", "--initial-branch=main")
	git(t, repo, "init", "--quiet", "--initial-branch=main")
	const origin = "https://github.com/acme/tool.git"
	git(t, repo, "remote", "add", "origin", origin)
	// The origin's address stays GitHub's; git reaches the folder instead.
	git(t, repo, "config", "url."+bare+".insteadOf", origin)
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "add", "a.txt")
	git(t, repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "--quiet", "-m", "first")
	git(t, repo, "push", "--quiet", "origin", "main")

	// What the landing entered, and what it did not.
	for name, body := range map[string]string{"a.txt": "two\n", "new.txt": "new\n", "stray.txt": "not landed\n"} {
		if err := os.WriteFile(filepath.Join(repo, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	var asked map[string]string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" {
			http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /user":
			w.Write([]byte(`{"id": 7, "login": "ada"}`))
		case "POST /repos/acme/tool/pulls":
			_ = json.NewDecoder(r.Body).Decode(&asked)
			w.WriteHeader(http.StatusCreated)
			w.Write([]byte(`{"html_url": "https://github.com/acme/tool/pull/1"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()

	c := &Client{Token: "secret", API: api.URL}
	got, err := c.Offer(context.Background(), Change{Repo: repo, Branch: "iflow/greet", Title: "Greet", Body: "why", Files: []string{"a.txt", "new.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	if got != "https://github.com/acme/tool/pull/1" {
		t.Errorf("answered %q", got)
	}
	if asked["head"] != "iflow/greet" || asked["base"] != "main" || asked["title"] != "Greet" {
		t.Errorf("the pull request was asked as %v", asked)
	}
	if files := git(t, bare, "ls-tree", "--name-only", "iflow/greet"); files != "a.txt\nnew.txt" {
		t.Errorf("the branch holds %q", files)
	}
	if a := git(t, bare, "show", "iflow/greet:a.txt"); a != "two" {
		t.Errorf("a.txt on the branch is %q", a)
	}
	if who := git(t, bare, "log", "-1", "--format=%an <%ae>", "iflow/greet"); who != "ada <7+ada@users.noreply.github.com>" {
		t.Errorf("committed as %q", who)
	}
	if main := git(t, bare, "log", "--format=%s", "main"); main != "first" {
		t.Errorf("the origin's main moved: %q", main)
	}
	if st := git(t, repo, "status", "--porcelain"); st != "?? stray.txt" {
		t.Errorf("left behind: %q", st)
	}
}
