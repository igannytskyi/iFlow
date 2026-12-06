package artifact

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Files is where a change's files are read from, by their paths as the
// method knows them: this machine's disk, or a copy of another machine's —
// the changes of a service on a server, kept beside a screen that shows
// them. A change read from a copy keeps the paths it has where it is
// carried, so that it is the same change to the service that carries it.
type Files interface {
	ReadFile(name string) ([]byte, error)
	Stat(name string) (fs.FileInfo, error)
	ReadDir(name string) ([]fs.DirEntry, error)
}

// Disk is this machine's files, where every path is what it says.
var Disk Files = disk{}

type disk struct{}

func (disk) ReadFile(name string) ([]byte, error)       { return os.ReadFile(name) }
func (disk) Stat(name string) (fs.FileInfo, error)      { return os.Stat(name) }
func (disk) ReadDir(name string) ([]fs.DirEntry, error) { return os.ReadDir(name) }

// Copy is the files under From, as another machine has them, read from a
// copy of them under To on this one. A path not under From is not there.
type Copy struct {
	From string // where the files are, on the machine they are carried on
	To   string // where the copy of them is, here
}

// Local is where the file at name, as it is named where it is carried, is
// kept here.
func (c Copy) Local(name string) (string, bool) {
	rel, err := filepath.Rel(c.From, name)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return filepath.Join(c.To, rel), true
}

func (c Copy) ReadFile(name string) ([]byte, error) {
	local, ok := c.Local(name)
	if !ok {
		return nil, &fs.PathError{Op: "read", Path: name, Err: fs.ErrNotExist}
	}
	return os.ReadFile(local)
}

func (c Copy) Stat(name string) (fs.FileInfo, error) {
	local, ok := c.Local(name)
	if !ok {
		return nil, &fs.PathError{Op: "stat", Path: name, Err: fs.ErrNotExist}
	}
	return os.Stat(local)
}

func (c Copy) ReadDir(name string) ([]fs.DirEntry, error) {
	local, ok := c.Local(name)
	if !ok {
		return nil, &fs.PathError{Op: "readdir", Path: name, Err: fs.ErrNotExist}
	}
	return os.ReadDir(local)
}

// Glob is the paths in f matching pattern, sorted; only the last part of
// the pattern may hold a wildcard, as every pattern the method reads by
// does.
func Glob(f Files, pattern string) ([]string, error) {
	dir, base := filepath.Split(pattern)
	if strings.ContainsAny(dir, "*?[") {
		return nil, &fs.PathError{Op: "glob", Path: pattern, Err: errors.New("a wildcard in a folder of the pattern")}
	}
	entries, err := f.ReadDir(filepath.Clean(dir))
	if err != nil {
		return nil, nil // no folder, no match, as filepath.Glob says
	}
	var out []string
	for _, e := range entries {
		ok, err := filepath.Match(base, e.Name())
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return out, nil
}
