package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/igannytskyi/iflow/internal/github"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// What a screen on another machine reads of a project it shows: the files
// of its changes, which it keeps a copy of and reads as a screen here reads
// them from the disk. What a change's candidates and baseline hold is not
// copied: their diffs and their agents' traces are asked of the service.

// uncopied is the folders of a change whose files a screen elsewhere asks
// about rather than copies.
var uncopied = []string{artifact.CandidatesDir, artifact.BaselineDir}

// changesOf is a project's changes folder, the project named by its
// absolute path on this machine.
func changesOf(project string) (string, error) {
	if !filepath.IsAbs(project) || filepath.Clean(project) != project {
		return "", &protocol.Error{Code: protocol.InvalidParams, Message: fmt.Sprintf("%q is no project's absolute path", project)}
	}
	return filepath.Join(project, "changes"), nil
}

// projectFiles is every file of a project's changes that a screen elsewhere
// copies, and the changes carried now, unless they stand as known says.
func projectFiles(p protocol.FilesParams) (protocol.ProjectFiles, error) {
	root, err := changesOf(p.Project)
	if err != nil {
		return protocol.ProjectFiles{}, err
	}
	var out protocol.ProjectFiles
	err = filepath.WalkDir(root, func(at string, d fs.DirEntry, err error) error {
		if err != nil {
			if at == root && errors.Is(err, fs.ErrNotExist) {
				return fs.SkipAll // a project with no changes yet
			}
			return err
		}
		rel, _ := filepath.Rel(root, at)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if parts := strings.Split(rel, "/"); len(parts) == 2 && slices.Contains(uncopied, parts[1]) {
				return fs.SkipDir
			}
			if len(strings.Split(rel, "/")) == 1 && rel != "." {
				if info, err := d.Info(); err == nil {
					out.Files = append(out.Files, protocol.FileStamp{Path: rel, Modified: info.ModTime().UTC(), Dir: true})
				}
				if artifact.Running(at) {
					out.Running = append(out.Running, at)
				}
			}
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil // gone between the listing and the look
		}
		out.Files = append(out.Files, protocol.FileStamp{Path: rel, Size: info.Size(), Modified: info.ModTime().UTC()})
		return nil
	})
	if err != nil {
		return protocol.ProjectFiles{}, err
	}
	h := sha256.New()
	for _, f := range out.Files {
		fmt.Fprintf(h, "%s\x00%d\x00%d\x00%t\n", f.Path, f.Size, f.Modified.UnixNano(), f.Dir)
	}
	for _, r := range out.Running {
		fmt.Fprintf(h, "running\x00%s\n", r)
	}
	out.Signature = hex.EncodeToString(h.Sum(nil))
	if p.Known != "" && p.Known == out.Signature {
		return protocol.ProjectFiles{Signature: out.Signature, Unchanged: true}, nil
	}
	return out, nil
}

// readFiles is the content of files of a project's changes, by their paths
// under its changes folder; a path that leaves it is refused.
func readFiles(p protocol.ReadParams) ([]protocol.FileData, error) {
	root, err := changesOf(p.Project)
	if err != nil {
		return nil, err
	}
	out := make([]protocol.FileData, 0, len(p.Paths))
	for _, rel := range p.Paths {
		if !filepath.IsLocal(filepath.FromSlash(rel)) {
			return nil, &protocol.Error{Code: protocol.InvalidParams, Message: fmt.Sprintf("%q is no path under the changes folder", rel)}
		}
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if errors.Is(err, fs.ErrNotExist) {
			continue // gone since it was listed: the next listing says so
		}
		if err != nil {
			return nil, err
		}
		out = append(out, protocol.FileData{Path: rel, Data: b})
	}
	return out, nil
}

// addProject keeps a project among the person's, by keep: a folder here,
// a repository cloned into the projects folder, under its name, with gh's
// token where it is given, or a new one made there, an empty repository.
func addProject(ctx context.Context, projects string, gh *github.Client, keep func(string) error, p protocol.AddParams) (protocol.Project, error) {
	dir := p.Path
	given := 0
	for _, v := range []string{p.Path, p.URL, p.New} {
		if v != "" {
			given++
		}
	}
	switch {
	case given > 1:
		return protocol.Project{}, &protocol.Error{Code: protocol.InvalidParams, Message: "a project is a folder, a repository or a new one, one of them"}
	case p.New != "":
		name := strings.TrimSpace(p.New)
		if name == "" || name != filepath.Base(name) || !filepath.IsLocal(name) || strings.HasPrefix(name, ".") {
			return protocol.Project{}, &protocol.Error{Code: protocol.InvalidParams, Message: fmt.Sprintf("%q is no name for a project: a name is one folder's, with no slash", p.New)}
		}
		if projects == "" {
			return protocol.Project{}, errors.New("the service has no folder to make projects in")
		}
		dir = filepath.Join(projects, name)
		if _, err := os.Stat(dir); err == nil {
			return protocol.Project{}, &protocol.Error{Code: protocol.InvalidParams, Message: dir + " is there already: a new project is made where nothing is"}
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return protocol.Project{}, err
		}
		if out, err := exec.CommandContext(ctx, "git", "init", "--quiet", "--initial-branch=main", dir).CombinedOutput(); err != nil {
			_ = os.Remove(dir)
			return protocol.Project{}, fmt.Errorf("%s could not be made a repository: %s", dir, strings.TrimSpace(string(out)))
		}
	case p.URL != "":
		name, err := repoName(p.URL)
		if err != nil {
			return protocol.Project{}, err
		}
		if projects == "" {
			return protocol.Project{}, errors.New("the service has no folder to clone projects into")
		}
		dir = filepath.Join(projects, name)
		if _, err := os.Stat(dir); err != nil {
			if err := os.MkdirAll(projects, 0o755); err != nil {
				return protocol.Project{}, err
			}
			args := []string{"clone", "--quiet", "--", p.URL, dir}
			cmd := exec.CommandContext(ctx, "git", args...)
			if gh != nil {
				cmd = gh.Git(ctx, "", args...)
			}
			if out, err := cmd.CombinedOutput(); err != nil {
				return protocol.Project{}, fmt.Errorf("%s could not be cloned: %s", p.URL, strings.TrimSpace(string(out)))
			}
		}
	case !filepath.IsAbs(dir):
		return protocol.Project{}, &protocol.Error{Code: protocol.InvalidParams, Message: fmt.Sprintf("%q is no absolute path", dir)}
	}
	dir = filepath.Clean(dir)
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return protocol.Project{}, &protocol.Error{Code: protocol.InvalidParams, Message: dir + " is no folder on the service's machine"}
	}
	if keep == nil {
		return protocol.Project{}, errors.New("the service keeps no projects")
	}
	if err := keep(dir); err != nil {
		return protocol.Project{}, err
	}
	return protocol.Project{Path: dir, Name: filepath.Base(dir)}, nil
}

// repositories is what gh's token reaches, each with the folder in
// projects it is cloned into and whether that is among mine already.
func repositories(ctx context.Context, gh *github.Client, projects string, mine func() []string) ([]protocol.Repository, error) {
	if gh == nil {
		return nil, errors.New("this service holds no GitHub token: mise run server:keys, then mise run server:setup")
	}
	rs, err := gh.Repositories(ctx)
	if err != nil {
		return nil, err
	}
	var have []string
	if mine != nil {
		have = mine()
	}
	out := make([]protocol.Repository, 0, len(rs))
	for _, r := range rs {
		p := protocol.Repository{Name: r.Name, URL: r.URL, Private: r.Private, Description: r.Description}
		if name, err := repoName(r.URL); err == nil && projects != "" {
			p.Path = filepath.Join(projects, name)
			p.Added = slices.Contains(have, p.Path)
		}
		out = append(out, p)
	}
	return out, nil
}

// repoName is the name a repository's URL gives the folder it is cloned
// into: its last part, without .git.
func repoName(raw string) (string, error) {
	p := raw
	if u, err := url.Parse(raw); err == nil && u.Path != "" {
		p = u.Path
	} else if _, after, ok := strings.Cut(raw, ":"); ok { // git@host:owner/repo.git
		p = after
	}
	name := strings.TrimSuffix(path.Base(strings.TrimSuffix(p, "/")), ".git")
	if name == "" || name == "." || name == "/" || !filepath.IsLocal(name) {
		return "", &protocol.Error{Code: protocol.InvalidParams, Message: fmt.Sprintf("%q names no repository", raw)}
	}
	return name, nil
}

// editChange keeps the change described as its person wrote it.
func editChange(p protocol.EditParams) error {
	c, err := artifact.Load(p.Dir)
	if err != nil {
		return err
	}
	return artifact.EditChange(c.Dir, c.Name(), p.Text, time.Now())
}
