package service

import (
	"bufio"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/igannytskyi/iflow/internal/artifact"
	"github.com/igannytskyi/iflow/internal/harness"
	"github.com/igannytskyi/iflow/internal/protocol"
	"github.com/igannytskyi/iflow/internal/textdiff"
)

// document is a change as its folder holds it, for a screen to show.
func document(dir string) (protocol.ChangeDoc, error) {
	sum, ok := changeOf(dir)
	if !ok {
		return protocol.ChangeDoc{}, &protocol.Error{Code: protocol.Refused, Message: dir + " is no change that can be read"}
	}
	c, err := artifact.Load(dir)
	if err != nil {
		return protocol.ChangeDoc{}, err
	}
	doc := protocol.ChangeDoc{Change: sum, Specification: c.Meta.Specification, Plan: c.Meta.Plan,
		Admission: c.Meta.Admission, Execution: c.Meta.Execution, Assurance: c.Meta.Assurance, Landing: c.Meta.Landing}
	// The change described; a change carried before it had one is described
	// by its specification's own document.
	for _, f := range []string{artifact.ChangeFile, string(artifact.Specification) + ".md"} {
		if b, err := os.ReadFile(filepath.Join(dir, f)); err == nil {
			doc.Document = string(b)
			break
		}
	}
	if doc.Record, err = record(dir); err != nil {
		return doc, err
	}
	costs, err := artifact.Costs(dir)
	if err != nil {
		return doc, err
	}
	for _, k := range costs {
		doc.Costs = append(doc.Costs, protocol.Cost{Area: k.Area, Unit: k.Unit, What: k.What, Actor: k.Actor, Model: k.Model,
			Handed: k.Handed, Input: k.Input, CacheRead: k.CacheRead, CacheWrite: k.CacheWrite, Output: k.Output,
			CostUSD: k.CostUSD, ElapsedMS: k.ElapsedMS})
	}
	return doc, nil
}

// trace is what the agent of a candidate did, as the candidate keeps it.
func trace(p protocol.TraceParams) ([]protocol.Event, error) {
	if filepath.Base(p.Candidate) != p.Candidate || p.Candidate == "" {
		return nil, &protocol.Error{Code: protocol.InvalidParams, Message: "a candidate is named by its id alone"}
	}
	f, err := os.Open(filepath.Join(p.Dir, "candidates", p.Candidate, "trace.jsonl"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []protocol.Event
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 16<<20)
	for sc.Scan() {
		var e harness.Event
		if json.Unmarshal(sc.Bytes(), &e) == nil {
			out = append(out, protocol.Event{At: e.At, Kind: string(e.Kind), Tool: e.Tool, Detail: e.Detail})
		}
	}
	return out, sc.Err()
}

// diff is what a candidate changed, file by file, against the estate as it
// stood before the change: the scope's files as the admission kept them,
// and, for a file the change made, nothing.
// CandidateDiff is what the candidate of the change in dir changed, file by
// file, as the service answers it: for a screen that reads the change's
// folder itself, as the window does.
func CandidateDiff(dir, candidate string) ([]protocol.FileDiff, error) {
	return diff(protocol.TraceParams{Dir: dir, Candidate: candidate})
}

func diff(p protocol.TraceParams) ([]protocol.FileDiff, error) {
	if filepath.Base(p.Candidate) != p.Candidate || p.Candidate == "" {
		return nil, &protocol.Error{Code: protocol.InvalidParams, Message: "a candidate is named by its id alone"}
	}
	files := filepath.Join(p.Dir, "candidates", p.Candidate, "files")
	var out []protocol.FileDiff
	err := filepath.WalkDir(files, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() == "CHANGES" {
			return err
		}
		rel, _ := filepath.Rel(files, path)
		rel = filepath.ToSlash(rel)
		after, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		before, existed, known := beforeChange(p.Dir, rel)
		if !known {
			out = append(out, protocol.FileDiff{Path: rel, Unrecorded: true})
			return nil
		}
		text, added, removed := textdiff.Unified(string(before), string(after), 3)
		out = append(out, protocol.FileDiff{Path: rel, Unified: text, Added: added, Removed: removed, New: !existed})
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return out, err
}

// beforeChange is rel as it stood before the change in dir, whether it
// existed, and whether that is known: as the admission kept it, or, where
// it kept nothing of it, as the estate holds it while the change has not
// landed. Once it has, the estate holds what the change made, and how the
// file stood before is not known.
func beforeChange(dir, rel string) (before []byte, existed, known bool) {
	base := filepath.Join(dir, "baseline", filepath.Base(rel))
	if b, err := os.ReadFile(base + ".before"); err == nil {
		return b, true, true
	}
	if _, err := os.Stat(base + ".absent"); err == nil {
		return nil, false, true
	}
	if _, err := os.Stat(filepath.Join(dir, string(artifact.Landing)+".json")); err == nil {
		return nil, false, false
	}
	b, err := os.ReadFile(filepath.Join(filepath.Dir(filepath.Dir(dir)), filepath.FromSlash(rel)))
	return b, err == nil, true
}

func ChangeDiff(dir string) ([]protocol.FileDiff, error) {
	st, err := os.Stat(dir)
	if err != nil {
		return nil, err
	}
	if !st.IsDir() {
		return nil, &protocol.Error{Code: protocol.InvalidParams, Message: dir + " is no change folder"}
	}
	entries, err := os.ReadDir(filepath.Join(dir, "candidates"))
	if err != nil {
		return nil, err
	}
	validPath := func(rel string) bool {
		c := filepath.Clean(rel)
		if filepath.IsAbs(rel) || filepath.IsAbs(c) {
			return false
		}
		return c != ".." && !strings.HasPrefix(c, ".."+string(filepath.Separator))
	}
	var seen []string
	named := map[string]bool{}
	keep := func(rel string) {
		if !named[rel] {
			named[rel] = true
			seen = append(seen, rel)
		}
	}
	last := map[string]string{}
	gone := map[string]bool{}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		base := filepath.Join(dir, "candidates", entry.Name())
		files := filepath.Join(base, "files")
		listing := filepath.Join(base, "CHANGES")
		b, err := os.ReadFile(listing)
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				return nil, err
			}
			// No listing: the files kept under files/ are the paths changed.
			err = filepath.WalkDir(files, func(path string, d fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if d.IsDir() || !d.Type().IsRegular() || d.Name() == "CHANGES" {
					return nil
				}
				rel, rerr := filepath.Rel(files, path)
				if rerr != nil {
					return rerr
				}
				rel = filepath.ToSlash(rel)
				keep(rel)
				last[rel] = filepath.Join(files, filepath.FromSlash(rel))
				delete(gone, rel)
				return nil
			})
			if err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					continue // no files/ either: this candidate contributes nothing
				}
				return nil, err
			}
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			word, rest, ok := strings.Cut(line, " ")
			if !ok {
				continue
			}
			switch word {
			case "changed":
				if !validPath(rest) {
					return nil, &protocol.Error{Code: protocol.InvalidParams, Message: "a path from a listing names " + rest + ", outside the change folder"}
				}
				keep(rest)
				last[rest] = filepath.Join(files, filepath.FromSlash(rest))
				delete(gone, rest)
			case "deleted":
				if !validPath(rest) {
					return nil, &protocol.Error{Code: protocol.InvalidParams, Message: "a path from a listing names " + rest + ", outside the change folder"}
				}
				keep(rest)
				delete(last, rest)
				gone[rest] = true
			}
		}
	}
	for i := 1; i < len(seen); i++ {
		for j := i; j > 0 && seen[j] < seen[j-1]; j-- {
			seen[j], seen[j-1] = seen[j-1], seen[j]
		}
	}
	var out []protocol.FileDiff
	for _, rel := range seen {
		before, existed, known := beforeChange(dir, rel)
		if !known {
			out = append(out, protocol.FileDiff{Path: rel, Unrecorded: true})
			continue
		}
		if gone[rel] {
			text, _, removed := textdiff.Unified(string(before), "", 3)
			out = append(out, protocol.FileDiff{Path: rel, Unified: text, Added: 0, Removed: removed})
			continue
		}
		after, err := os.ReadFile(last[rel])
		if err != nil {
			return nil, err
		}
		text, added, removed := textdiff.Unified(string(before), string(after), 3)
		out = append(out, protocol.FileDiff{Path: rel, Unified: text, Added: added, Removed: removed, New: !existed})
	}
	return out, nil
}
