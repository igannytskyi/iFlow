package workspace

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/igannytskyi/iflow/internal/atomicfile"
	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// Source is a service a copy of a project's changes is kept from.
type Source interface {
	Files(ctx context.Context, project, known string) (protocol.ProjectFiles, error)
	ReadFiles(ctx context.Context, project string, paths []string) ([]protocol.FileData, error)
}

// readBatch is how much is asked for in one read: well under what one
// message of the protocol may hold.
const readBatch = 16 << 20

// Kept is a copy of one project's changes, kept beside a screen of a
// service on another machine and brought to how they stand there: the
// screen reads them from it, through Within, as it reads its own disk.
type Kept struct {
	Project string        // the project's folder, where the service is
	Within  artifact.Copy // where the copy is kept, the service's paths mapped into it

	mu      sync.Mutex
	known   string
	running map[string]bool
}

// changes is the project's changes folder, as the service has it and as
// the copy has it.
func (k *Kept) changes() (there, here string, err error) {
	there = filepath.Join(k.Project, "changes")
	here, ok := k.Within.Local(there)
	if !ok {
		return "", "", errors.New(k.Project + " is outside the copy")
	}
	return there, here, nil
}

// Running says whether a run carries the change in dir now, as the service
// last said.
func (k *Kept) Running(dir string) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.running[dir]
}

// Sync brings the copy to how the project's changes stand at src, reading
// only what moved; moved says whether anything did.
func (k *Kept) Sync(ctx context.Context, src Source) (moved bool, err error) {
	k.mu.Lock()
	known := k.known
	k.mu.Unlock()
	listed, err := src.Files(ctx, k.Project, known)
	if err != nil {
		return false, err
	}
	if listed.Unchanged {
		return false, nil
	}
	_, here, err := k.changes()
	if err != nil {
		return false, err
	}
	want := map[string]protocol.FileStamp{}
	var stale []protocol.FileStamp
	for _, f := range listed.Files {
		want[f.Path] = f
		if f.Dir {
			continue
		}
		st, err := os.Stat(filepath.Join(here, filepath.FromSlash(f.Path)))
		if err != nil || st.Size() != f.Size || !st.ModTime().Equal(f.Modified) {
			stale = append(stale, f)
		}
	}
	if err := k.fetch(ctx, src, here, stale); err != nil {
		return false, err
	}
	if err := prune(here, want); err != nil {
		return false, err
	}
	// A change's folder last, as the service has it: its time is when a
	// document was last added to it, which writing the copy moved.
	for _, f := range listed.Files {
		if f.Dir {
			dir := filepath.Join(here, filepath.FromSlash(f.Path))
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return false, err
			}
			_ = os.Chtimes(dir, f.Modified, f.Modified)
		}
	}
	running := map[string]bool{}
	for _, r := range listed.Running {
		running[r] = true
	}
	k.mu.Lock()
	k.known, k.running = listed.Signature, running
	k.mu.Unlock()
	return true, nil
}

// fetch reads the files stale from src, a batch at a time, and writes each
// into the copy with the time it has where it is.
func (k *Kept) fetch(ctx context.Context, src Source, here string, stale []protocol.FileStamp) error {
	stamps := map[string]protocol.FileStamp{}
	for len(stale) > 0 {
		var paths []string
		var size int64
		for len(stale) > 0 && (len(paths) == 0 || size+stale[0].Size <= readBatch) {
			paths = append(paths, stale[0].Path)
			stamps[stale[0].Path] = stale[0]
			size += stale[0].Size
			stale = stale[1:]
		}
		got, err := src.ReadFiles(ctx, k.Project, paths)
		if err != nil {
			return err
		}
		for _, f := range got {
			if !filepath.IsLocal(filepath.FromSlash(f.Path)) {
				return errors.New(f.Path + " is no path under the changes folder")
			}
			local := filepath.Join(here, filepath.FromSlash(f.Path))
			if err := atomicfile.Write(local, f.Data, 0o644); err != nil {
				return err
			}
			if s, ok := stamps[f.Path]; ok {
				_ = os.Chtimes(local, s.Modified, s.Modified)
			}
		}
	}
	return nil
}

// prune takes from the copy what is no longer where it was copied from: a
// file gone there, and a change's folder gone with every file in it.
func prune(here string, want map[string]protocol.FileStamp) error {
	err := filepath.WalkDir(here, func(at string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if at == here {
			return nil
		}
		rel, _ := filepath.Rel(here, at)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if !strings.Contains(rel, "/") {
				if _, ok := want[rel]; !ok {
					if err := os.RemoveAll(at); err != nil {
						return err
					}
					return fs.SkipDir
				}
			}
			return nil
		}
		if _, ok := want[rel]; !ok {
			return os.Remove(at)
		}
		return nil
	})
	return err
}
