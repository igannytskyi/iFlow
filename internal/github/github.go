// Package github reaches the repositories a service's projects are kept
// in on GitHub, with a person's token: a private one cloned, and a landed
// change committed to a branch of its own, pushed and offered as a pull
// request.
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

// Git is git run in dir with args, its requests to GitHub answered with
// the token, and its prompts off: a service has no terminal to ask in.
func (c *Client) Git(ctx context.Context, dir string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "git", append([]string{
		// Any helper of the machine's is set aside first, so that only the
		// token answers.
		"-c", "credential.https://github.com.helper=",
		"-c", "credential.https://github.com.helper=" + helper,
	}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), tokenEnv+"="+c.Token, "GIT_TERMINAL_PROMPT=0")
	return cmd
}

// Change is a landed change to offer: the files it entered, relative to
// the repository, and what the pull request says.
type Change struct {
	// Repo is the repository's folder; Branch the branch it is pushed to.
	Repo, Branch string
	Title, Body  string
	Files        []string
}

// Offer commits the change's files on the branch the repository is on,
// pushes that commit to the change's own branch, and opens a pull request
// of it into the branch it was made on — or finds the one open already.
// It answers with the pull request's address.
func (c *Client) Offer(ctx context.Context, ch Change) (string, error) {
	if len(ch.Files) == 0 {
		return "", errors.New("the change entered no file")
	}
	origin, err := c.output(ctx, ch.Repo, "config", "--get", "remote.origin.url")
	if err != nil {
		return "", fmt.Errorf("the repository has no origin: %w", err)
	}
	owner, name, ok := Repository(origin)
	if !ok {
		return "", fmt.Errorf("its origin %s is not on GitHub", origin)
	}
	base, err := c.output(ctx, ch.Repo, "symbolic-ref", "--short", "HEAD")
	if err != nil {
		return "", errors.New("the repository is on no branch, so there is none to offer the change to")
	}
	me, err := c.user(ctx)
	if err != nil {
		return "", err
	}
	add := append([]string{"add", "--"}, ch.Files...)
	if _, err := c.output(ctx, ch.Repo, add...); err != nil {
		return "", err
	}
	commit := append([]string{"-c", "user.name=" + me.name(), "-c", "user.email=" + me.email(),
		"commit", "--quiet", "--no-verify", "-m", ch.Title, "-m", ch.Body, "--"}, ch.Files...)
	if _, err := c.output(ctx, ch.Repo, commit...); err != nil {
		return "", fmt.Errorf("the change could not be committed: %w", err)
	}
	// The branch is the change's own: carried again, it is pushed anew.
	if _, err := c.output(ctx, ch.Repo, "push", "--quiet", "origin", "+HEAD:refs/heads/"+ch.Branch); err != nil {
		return "", fmt.Errorf("%s could not be pushed: %w", ch.Branch, err)
	}
	return c.pull(ctx, owner, name, ch, base)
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
