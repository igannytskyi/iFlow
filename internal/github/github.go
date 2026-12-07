// Package github reaches the repositories a service's projects are kept
// in on GitHub, with a person's token: a private one cloned, a checkout
// brought up to its origin, and a landed change committed on a branch of
// its own, laid alone on origin's branch in a worktree of its own, pushed
// and offered as a pull request.
package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
)

// TokenEnv is the variable a service is handed its GitHub token in.
const TokenEnv = "GITHUB_TOKEN"

// API is where GitHub's REST API answers.
const API = "https://api.github.com"

// tokenEnv is the variable git's credential helper reads the token from:
// the token goes to git in its environment, never on its command line,
// where every process could read it.
const tokenEnv = "IFLOW_GITHUB_TOKEN"

// helper answers git's request for credentials with the token, as the user
// GitHub takes a token for.
const helper = `!f() { test "$1" = get && echo username=x-access-token && echo "password=$` + tokenEnv + `"; }; f`

// Client is a person's token for GitHub, and the API it is shown to.
type Client struct {
	Token string
	// API is GitHub's REST API; API where "".
	API string
	// HTTP sends the requests; http.DefaultClient where nil.
	HTTP *http.Client
}

// FromEnv is a client with the token in TokenEnv, or nil where it is not
// set: a service given no token clones only what anyone may, and offers
// nothing for review.
func FromEnv() *Client {
	t := strings.TrimSpace(os.Getenv(TokenEnv))
	if t == "" {
		return nil
	}
	return &Client{Token: t}
}

// Git is git run in dir with args, its requests to GitHub made over HTTPS
// and answered with the token, and its prompts off: a service has no
// terminal to ask in.
func (c *Client) Git(ctx context.Context, dir string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "git", append([]string{
		// Any helper of the machine's is set aside first, so that only the
		// token answers.
		"-c", "credential.https://github.com.helper=",
		"-c", "credential.https://github.com.helper=" + helper,
		// The token is good over HTTPS alone, and a server holds no SSH key
		// GitHub knows: a repository named by its SSH address is reached
		// over HTTPS, the address itself left as it was named.
		"-c", "url.https://github.com/.insteadOf=git@github.com:",
		"-c", "url.https://github.com/.insteadOf=ssh://git@github.com/",
	}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), tokenEnv+"="+c.Token, "GIT_TERMINAL_PROMPT=0")
	return cmd
}

// Reaches says whether the origin of the repository in repo is on GitHub.
func (c *Client) Reaches(ctx context.Context, repo string) bool {
	origin, err := c.output(ctx, repo, "config", "--get", "remote.origin.url")
	if err != nil {
		return false
	}
	_, _, ok := Repository(origin)
	return ok
}

// Sync brings the branch the repository in repo is on up to the same
// branch of its origin: what landed there since is fetched, and the
// commits made here that origin does not hold yet are laid on it — those
// origin took already, through their pull requests, fall away. It says
// whether the branch moved. A checkout holding changes not committed, or
// commits that cannot be laid on origin's, is left as it was, and the
// error says why. An origin that holds no such branch yet, as a
// repository just made on GitHub, has nothing to bring it up to.
func (c *Client) Sync(ctx context.Context, repo string) (moved bool, err error) {
	base, err := c.branch(ctx, repo)
	if err != nil {
		return false, err
	}
	if held, err := c.holds(ctx, repo, base); err != nil || !held {
		return false, err
	}
	if _, err := c.output(ctx, repo, "fetch", "--quiet", "origin", base); err != nil {
		return false, fmt.Errorf("origin's %s could not be fetched: %w", base, err)
	}
	if dirty, err := c.output(ctx, repo, "status", "--porcelain", "--untracked-files=no"); err != nil || dirty != "" {
		return false, fmt.Errorf("the checkout holds changes not committed, so it is not brought up to origin: %s", strings.ReplaceAll(dirty, "\n", "; "))
	}
	was, _ := c.output(ctx, repo, "rev-parse", "HEAD")
	me, err := c.user(ctx)
	if err != nil {
		return false, err
	}
	if _, err := c.output(ctx, repo, me.as("rebase", "--quiet", "origin/"+base)...); err != nil {
		_, _ = c.output(ctx, repo, "rebase", "--abort")
		return false, fmt.Errorf("what was committed here could not be laid on origin's %s: %w", base, err)
	}
	now, _ := c.output(ctx, repo, "rev-parse", "HEAD")
	return now != was, nil
}

// Commit commits files, relative to repo, as the account the token is
// GitHub's for, on branch: the change's own, started where the repository
// is, so that the branch the repository was on moves only when the change
// is merged into it. A change refused or closed leaves that branch as it
// was. The repository is left on branch, holding the change, and Commit
// answers with the commit and the branch it was on, which Switch puts it
// back on. A repository with no commit yet has no ground to start a branch
// from: the files are committed on the branch it is on, which the first
// landing becomes, and the branch it was on is "".
func (c *Client) Commit(ctx context.Context, repo, branch, title, body string, files []string) (commit, was string, err error) {
	if len(files) == 0 {
		return "", "", errors.New("there is no file to commit")
	}
	me, err := c.user(ctx)
	if err != nil {
		return "", "", err
	}
	if _, err := c.output(ctx, repo, "rev-parse", "--verify", "--quiet", "HEAD"); err == nil {
		if was, err = c.branch(ctx, repo); err != nil {
			return "", "", err
		}
		// Carried again, the change's branch is started anew.
		if _, err := c.output(ctx, repo, "switch", "--quiet", "--force-create", branch); err != nil {
			return "", "", fmt.Errorf("the change's branch %s could not be started: %w", branch, err)
		}
	}
	if _, err := c.output(ctx, repo, append([]string{"add", "--"}, files...)...); err != nil {
		return "", was, err
	}
	if _, err := c.output(ctx, repo, me.as(append([]string{"commit", "--quiet", "--no-verify", "-m", title, "-m", body, "--"}, files...)...)...); err != nil {
		return "", was, fmt.Errorf("it could not be committed: %w", err)
	}
	commit, err = c.output(ctx, repo, "rev-parse", "HEAD")
	return commit, was, err
}

// Switch puts the repository in repo on branch, as Commit found it.
func (c *Client) Switch(ctx context.Context, repo, branch string) error {
	if _, err := c.output(ctx, repo, "switch", "--quiet", branch); err != nil {
		return fmt.Errorf("it could not be put back on %s: %w", branch, err)
	}
	return nil
}

// Change is a commit to offer for review, and what its pull request says.
type Change struct {
	// Repo is the repository's folder; Commit the commit in it.
	Repo, Commit string
	// Branch is the change's own, which the pull request is of.
	Branch string
	// Base is the branch the pull request is into: the one the repository
	// is on, where "".
	Base        string
	Title, Body string
}

// Offered is a change offered for review.
type Offered struct {
	// URL is the pull request's address.
	URL string
	// Stacked is set where the commit could not be laid on origin's branch
	// alone, and was pushed with the commits made here before it that
	// origin does not hold yet: its pull request holds theirs too.
	Stacked bool
	// First is set where origin held no such branch yet, as a repository
	// just made on GitHub: the commit, with those before it, became that
	// branch, there being nothing to review it against, and URL is the
	// branch's address.
	First bool
}

// Offer lays the change's commit, alone, on the branch its repository is
// on as origin holds it — in a worktree of its own, so that neither the
// checkout nor another change's offer is touched — pushes that to the
// change's branch, and opens a pull request of it into origin's branch, or
// finds the one open already. A change of each intent so reaches review
// apart from every other, whichever of them is merged first. Into an
// origin that holds no such branch yet the commit is pushed as that branch.
func (c *Client) Offer(ctx context.Context, ch Change) (Offered, error) {
	origin, err := c.output(ctx, ch.Repo, "config", "--get", "remote.origin.url")
	if err != nil {
		return Offered{}, fmt.Errorf("the repository has no origin: %w", err)
	}
	owner, name, ok := Repository(origin)
	if !ok {
		return Offered{}, fmt.Errorf("its origin %s is not on GitHub", origin)
	}
	base := ch.Base
	if base == "" {
		if base, err = c.branch(ctx, ch.Repo); err != nil {
			return Offered{}, err
		}
	}
	me, err := c.user(ctx)
	if err != nil {
		return Offered{}, err
	}
	held, err := c.holds(ctx, ch.Repo, base)
	if err != nil {
		return Offered{}, err
	}
	if !held {
		// Not forced: should the branch have appeared meanwhile, it is not
		// overwritten.
		if _, err := c.output(ctx, ch.Repo, "push", "--quiet", "origin", ch.Commit+":refs/heads/"+base); err != nil {
			return Offered{}, fmt.Errorf("origin holds no %s, and it could not be pushed as it: %w", base, err)
		}
		return Offered{URL: "https://github.com/" + owner + "/" + name + "/tree/" + base, First: true}, nil
	}
	if _, err := c.output(ctx, ch.Repo, "fetch", "--quiet", "origin", base); err != nil {
		return Offered{}, fmt.Errorf("origin's %s could not be fetched: %w", base, err)
	}
	tree, err := os.MkdirTemp("", "iflow-offer-")
	if err != nil {
		return Offered{}, err
	}
	defer os.RemoveAll(tree)
	if _, err := c.output(ctx, ch.Repo, "worktree", "add", "--quiet", "--detach", tree, "origin/"+base); err != nil {
		return Offered{}, fmt.Errorf("a worktree could not be made: %w", err)
	}
	defer c.output(context.WithoutCancel(ctx), ch.Repo, "worktree", "remove", "--force", tree)
	var o Offered
	push := []string{"push", "--quiet", "origin", "+HEAD:refs/heads/" + ch.Branch}
	if _, err := c.output(ctx, tree, me.as("cherry-pick", ch.Commit)...); err != nil {
		_, _ = c.output(ctx, tree, "cherry-pick", "--abort")
		o.Stacked = true
		push = []string{"push", "--quiet", "origin", "+" + ch.Commit + ":refs/heads/" + ch.Branch}
	}
	// The branch is the change's own: carried again, it is pushed anew.
	if _, err := c.output(ctx, tree, push...); err != nil {
		return Offered{}, fmt.Errorf("%s could not be pushed: %w", ch.Branch, err)
	}
	body := ch.Body
	if o.Stacked {
		body += "\n\nIt could not be laid on " + base + " as origin holds it alone, so it is offered on what landed before it and is not merged yet: those commits are here too."
	}
	o.URL, err = c.pull(ctx, owner, name, Change{Branch: ch.Branch, Title: ch.Title, Body: body}, base)
	return o, err
}

// branch is the branch the repository in repo is on.
func (c *Client) branch(ctx context.Context, repo string) (string, error) {
	b, err := c.output(ctx, repo, "symbolic-ref", "--short", "HEAD")
	if err != nil {
		return "", errors.New("the repository is on no branch")
	}
	return b, nil
}

// holds says whether origin holds the branch base.
func (c *Client) holds(ctx context.Context, repo, base string) (bool, error) {
	var errb bytes.Buffer
	cmd := c.Git(ctx, repo, "ls-remote", "--quiet", "--exit-code", "--heads", "origin", "refs/heads/"+base)
	cmd.Stderr = &errb
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return true, nil
	case errors.As(err, &exit) && exit.ExitCode() == 2: // --exit-code: no such ref
		return false, nil
	case strings.TrimSpace(errb.String()) != "":
		return false, fmt.Errorf("origin could not be reached: %s", strings.TrimSpace(errb.String()))
	default:
		return false, fmt.Errorf("origin could not be reached: %w", err)
	}
}

// output is what git, run as Git runs it, writes, trimmed; or what it says
// went wrong.
func (c *Client) output(ctx context.Context, dir string, args ...string) (string, error) {
	var out, errb bytes.Buffer
	cmd := c.Git(ctx, dir, args...)
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		if s := strings.TrimSpace(errb.String() + out.String()); s != "" {
			return "", errors.New(s)
		}
		return "", err
	}
	return strings.TrimSpace(out.String()), nil
}

// Repository is the owner and the name of the repository on GitHub that
// a remote's address names, over HTTPS or SSH.
func Repository(remote string) (owner, name string, ok bool) {
	var p string
	switch {
	case strings.HasPrefix(remote, "git@github.com:"):
		p = strings.TrimPrefix(remote, "git@github.com:")
	default:
		u, err := url.Parse(remote)
		if err != nil || u.Hostname() != "github.com" || (u.Scheme != "https" && u.Scheme != "ssh") {
			return "", "", false
		}
		p = strings.TrimPrefix(u.Path, "/")
	}
	owner, name, ok = strings.Cut(strings.TrimSuffix(strings.TrimSuffix(p, "/"), ".git"), "/")
	if !ok || owner == "" || name == "" || strings.Contains(name, "/") {
		return "", "", false
	}
	return owner, name, true
}

// account is who the token is GitHub's for.
type account struct {
	ID    int64  `json:"id"`
	Login string `json:"login"`
	Name  string `json:"name"`
}

func (a account) name() string {
	if a.Name != "" {
		return a.Name
	}
	return a.Login
}

// as is git's arguments args, run as the account: its commits its own.
func (a account) as(args ...string) []string {
	return append([]string{"-c", "user.name=" + a.name(), "-c", "user.email=" + a.email()}, args...)
}

// email is the address GitHub keeps private for the account and still
// counts its commits by.
func (a account) email() string {
	return fmt.Sprintf("%d+%s@users.noreply.github.com", a.ID, a.Login)
}

func (c *Client) user(ctx context.Context) (account, error) {
	var a account
	if err := c.call(ctx, http.MethodGet, "/user", nil, &a); err != nil {
		return account{}, fmt.Errorf("GitHub does not say whose the token is: %w", err)
	}
	return a, nil
}

// Repo is a repository the token reaches.
type Repo struct {
	// Name is the owner's and the repository's, owner/name.
	Name string `json:"full_name"`
	// URL is where it is cloned from, over HTTPS.
	URL         string `json:"clone_url"`
	Private     bool   `json:"private"`
	Description string `json:"description"`
}

// pageSize is the most repositories GitHub answers with at once.
const pageSize = 100

// Repositories is every repository the token reaches, the one pushed to
// last first.
func (c *Client) Repositories(ctx context.Context) ([]Repo, error) {
	var all []Repo
	for page := 1; ; page++ {
		var some []Repo
		q := url.Values{"per_page": {fmt.Sprint(pageSize)}, "page": {fmt.Sprint(page)}, "sort": {"pushed"}}
		if err := c.call(ctx, http.MethodGet, "/user/repos?"+q.Encode(), nil, &some); err != nil {
			return nil, fmt.Errorf("GitHub does not say which repositories the token reaches: %w", err)
		}
		all = append(all, some...)
		if len(some) < pageSize {
			return all, nil
		}
	}
}

// pull opens the pull request of the change's branch into base, or finds
// the one open already, and answers with its address.
func (c *Client) pull(ctx context.Context, owner, name string, ch Change, base string) (string, error) {
	var pr struct {
		URL string `json:"html_url"`
	}
	at := "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(name) + "/pulls"
	err := c.call(ctx, http.MethodPost, at, map[string]string{"title": ch.Title, "body": ch.Body, "head": ch.Branch, "base": base}, &pr)
	var refused *refusal
	if errors.As(err, &refused) && refused.status == http.StatusUnprocessableEntity {
		var open []struct {
			URL string `json:"html_url"`
		}
		q := url.Values{"head": {owner + ":" + ch.Branch}, "state": {"open"}}
		if err := c.call(ctx, http.MethodGet, at+"?"+q.Encode(), nil, &open); err == nil && len(open) > 0 {
			return open[0].URL, nil
		}
	}
	if err != nil {
		return "", fmt.Errorf("the pull request could not be opened: %w", err)
	}
	return pr.URL, nil
}

// refusal is GitHub's answer to a request it did not carry out.
type refusal struct {
	status  int
	message string
}

func (r *refusal) Error() string { return fmt.Sprintf("%d %s", r.status, r.message) }

// call sends a request to the API with the token, the body as JSON, and
// reads the answer into out.
func (c *Client) call(ctx context.Context, method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	api := c.API
	if api == "" {
		api = API
	}
	req, err := http.NewRequestWithContext(ctx, method, api+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 {
		var m struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(b, &m)
		return &refusal{status: resp.StatusCode, message: m.Message}
	}
	return json.Unmarshal(b, out)
}
