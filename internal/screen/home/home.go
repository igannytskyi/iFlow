// Package home is what is kept of the person between sessions, beside
// their iflow configuration and never in a project: which projects they
// work on. Every screen reads it from here, so that the window and a
// terminal show the same projects.
package home

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/igannytskyi/iflow/internal/atomicfile"
)

// DeskFile is where the workbench keeps what it remembers: the projects,
// and how the window was left.
func DeskFile() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "iflow", "desk.json")
}

// Projects is the folders of the projects the person works on, in the
// order they were added; one no longer on disk is left out.
func Projects() []string {
	var kept struct {
		Projects []string `json:"projects"`
	}
	if b, err := os.ReadFile(DeskFile()); err == nil {
		_ = json.Unmarshal(b, &kept)
	}
	return slices.DeleteFunc(kept.Projects, func(p string) bool {
		st, err := os.Stat(p)
		return err != nil || !st.IsDir()
	})
}

// Add keeps path among the person's projects, after those there; one kept
// already stays where it is.
func Add(path string) error {
	return edit(func(ps []string) []string {
		if slices.Contains(ps, path) {
			return ps
		}
		return append(ps, path)
	})
}

// Forget takes path from the person's projects; its folder is left as it is.
func Forget(path string) error {
	return edit(func(ps []string) []string {
		return slices.DeleteFunc(ps, func(p string) bool { return p == path })
	})
}

// edit changes the projects kept, leaving the rest of what the workbench
// keeps beside them as it was.
func edit(change func([]string) []string) error {
	file := DeskFile()
	if file == "" {
		return errors.New("no configuration folder to keep the projects in")
	}
	kept := map[string]json.RawMessage{}
	if b, err := os.ReadFile(file); err == nil {
		if err := json.Unmarshal(b, &kept); err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
	}
	var ps []string
	if raw, ok := kept["projects"]; ok {
		if err := json.Unmarshal(raw, &ps); err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
	}
	raw, err := json.Marshal(change(ps))
	if err != nil {
		return err
	}
	kept["projects"] = raw
	b, err := json.MarshalIndent(kept, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Write(file, append(b, '\n'), 0o600)
}
