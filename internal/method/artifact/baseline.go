package artifact

import (
	"os"
	"path"
	"path/filepath"
)

// BaselineDir is where a change keeps how the estate stood before it, as
// admission captured it: for each file the change may write, its content as
// <path>.before, or <path>.absent where it did not exist.
const BaselineDir = "baseline"

// CandidatesDir is where a change keeps what each unit's executor made: a
// folder a candidate, its files and its agent's trace in it.
const CandidatesDir = "candidates"

// BaselineOf is where the prior state of rel is kept in the change in dir,
// as a path under the change's folder, without its ending: the file's whole
// path, so that two files of one name in two folders are kept apart.
func BaselineOf(rel string) string { return path.Join(BaselineDir, path.Clean(rel)) }

// Prior is how rel stood before the change in dir: its content and whether
// it existed, and whether that is known — whether admission captured it.
// A change admitted before files were kept by their whole path is read by
// the name alone, as it kept them.
func Prior(dir, rel string) (before []byte, existed, known bool) {
	for _, at := range []string{BaselineOf(rel), path.Join(BaselineDir, path.Base(rel))} {
		base := filepath.Join(dir, filepath.FromSlash(at))
		if b, err := os.ReadFile(base + ".before"); err == nil {
			return b, true, true
		}
		if _, err := os.Stat(base + ".absent"); err == nil {
			return nil, false, true
		}
	}
	return nil, false, false
}
