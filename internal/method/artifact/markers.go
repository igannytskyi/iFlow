package artifact

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// RunningFile marks a change a run is carrying now, wherever that run was
// started — the workbench, a terminal, another window — with its process:
// what is in it is not a stopped task but one at work.
const RunningFile = ".running"

// Running reports whether a live process is carrying the change in dir.
func Running(dir string) bool {
	b, err := os.ReadFile(filepath.Join(dir, RunningFile))
	if err != nil {
		return false
	}
	var pid int
	if _, err := fmt.Sscan(string(b), &pid); err != nil || pid <= 0 {
		return false
	}
	p, err := os.FindProcess(pid)
	return err == nil && p.Signal(syscall.Signal(0)) == nil
}

// DecisionsFile is where a project keeps, in its changes folder, what its
// person decided — answers to what reviewers asked, reasons a
// specification was sent back — so that no later author asks again what
// was settled once. Area 10: knowledge kept because something could have
// shown it wrong, and nothing has yet.
const DecisionsFile = "decisions.md"

// Folders lists the change folders under each root: a root that is itself a
// change is taken as one, a directory of changes as many.
func Folders(roots ...string) []string { return FoldersIn(Disk, roots...) }

// FoldersIn lists the change folders under each root, in f.
func FoldersIn(f Files, roots ...string) []string {
	var out []string
	for _, root := range roots {
		if _, err := f.Stat(filepath.Join(root, string(Intent)+".md")); err == nil {
			out = append(out, root)
			continue
		}
		entries, err := f.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if _, err := f.Stat(filepath.Join(root, e.Name(), string(Intent)+".md")); e.IsDir() && err == nil {
				out = append(out, filepath.Join(root, e.Name()))
			}
		}
	}
	return out
}

// ConsoleDir is the folder of a change where what the commands its run
// starts say is kept as they say it, one file for each who: for a person
// to follow, never landed and never read to decide anything.
const ConsoleDir = "console"
