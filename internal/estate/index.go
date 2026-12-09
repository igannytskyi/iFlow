package estate

import (
	"bufio"
	"bytes"
	"encoding/gob"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/igannytskyi/iflow/internal/atomicfile"
	"github.com/igannytskyi/iflow/internal/estate/reader"
)

// Record is what one file was found to hold, and what it was derived from.
// It is the cache's unit: a file whose stamp and reader have not moved is not
// read again.
type Record struct {
	Commit string `json:"commit"`
	// Digest is the file's contents, as derived: what the record stands for.
	Digest     string          `json:"digest"`
	When       string          `json:"when"`
	ReadBy     string          `json:"read_by"`
	Symbols    []reader.Symbol `json:"symbols"`
	Fields     []reader.Symbol `json:"fields,omitempty"`
	Calls      []reader.Call   `json:"calls"`
	Unresolved []string        `json:"unresolved"`
	// Size and Mod are what the file's metadata said when it was read: a
	// file whose size and modification time have not moved is not read
	// again to be digested.
	Size int64 `json:"size,omitempty"`
	Mod  int64 `json:"mod,omitempty"`
}

// unmoved says whether f still holds what rec was derived from, by its
// metadata alone: its size and modification time as they were, and written
// long enough before it was read that it could not have been written again
// in the same tick of a coarse clock.
func (rec *Record) unmoved(f file, how string) bool {
	return rec != nil && rec.ReadBy == how && rec.Calls != nil && rec.Size == f.size && rec.Mod == f.mod.UnixNano() && rec.Mod != 0 && !f.racy
}

// Ref is one reference: which file makes it, to what name, and how.
type Ref struct {
	From string
	Name string
	Kind reader.Kind
}

// Unresolved is one thing a reader could not resolve, and where.
type Unresolved struct {
	File string
	Why  string
}

// Index is every symbol the estate defines, every reference between files,
// and what could not be resolved.
type Index struct {
	// Defines maps a name to every file defining it, once per definition: a
	// name defined twice in one file is two candidates for a caller.
	Defines map[string][]string
	// Names are the defined names in the order they were first met.
	Names      []string
	Refs       []Ref
	Unresolved []Unresolved
	// Files holds each source's record, for the lines things sit on.
	Files map[string]*Record
}

// CacheFile is where the index as last derived is kept: in gob, which a
// command that starts, asks once and ends reads in a few milliseconds where
// it took sixty in JSON. Nothing but this package reads it, and it is
// disposable: one that does not read is derived again.
func (r *Repo) CacheFile() string { return filepath.Join(r.Home(), "index.gob") }

// Cached is the index as last derived, or nothing.
func (r *Repo) Cached() map[string]*Record {
	out := map[string]*Record{}
	f, err := os.Open(r.CacheFile())
	if err != nil {
		return out
	}
	defer f.Close()
	if gob.NewDecoder(bufio.NewReader(f)).Decode(&out) != nil {
		return map[string]*Record{}
	}
	return out
}

// Index derives what moved since the cache was written and reads the rest
// from it. Files are read concurrently, one parser per worker; the answer is
// assembled in path order, so it does not depend on which finished first.
func (r *Repo) Index() (*Index, error) {
	r.indexOnce.Do(func() { r.index, r.indexErr = r.derive() })
	return r.index, r.indexErr
}

// derive reads every source whose contents moved since what it was last
// derived from — the cache, or, for a repository over another, the other's
// index — and keeps the rest as it was.
func (r *Repo) derive() (*Index, error) {
	how := reader.Derivation()
	var was map[string]*Record
	switch prior := r.before(); {
	case prior != nil:
		pix, err := prior.Index()
		if err != nil {
			return nil, err
		}
		was = pix.Files
	default:
		was = r.Cached()
	}
	if r.base != nil {
		bix, err := r.base.Index()
		if err != nil {
			return nil, err
		}
		was = bix.Files
	}
	files := r.sourceFiles()
	sources := make([]string, len(files))
	for i, f := range files {
		sources[i] = f.rel
	}
	recs := make([]*Record, len(sources))
	var moved atomic.Int32
	problems := make([]string, len(sources))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range runtime.GOMAXPROCS(0) {
		wg.Go(func() {
			for i := range jobs {
				rel, f := sources[i], files[i]
				if keep := was[rel]; keep.unmoved(f, how) {
					recs[i] = keep
					continue
				}
				src, err := os.ReadFile(r.abs(rel))
				if err != nil {
					problems[i] = "file could not be read"
					continue
				}
				digest := digestOf(src)
				moved.Add(1)
				if keep := was[rel]; keep != nil && keep.Digest == digest && keep.ReadBy == how && keep.Calls != nil {
					again := *keep
					again.Size, again.Mod = f.size, f.mod.UnixNano()
					recs[i] = &again
					continue
				}
				commit, when := r.stamp(rel, digest)
				got := reader.Read(rel, src)
				recs[i] = &Record{Commit: commit, Digest: digest, When: when, ReadBy: how,
					Symbols: nonNil(got.Symbols), Fields: got.Fields, Calls: nonNil(got.Calls), Unresolved: nonNil(got.Unresolved),
					Size: f.size, Mod: f.mod.UnixNano()}
			}
		})
	}
	for i := range sources {
		jobs <- i
	}
	close(jobs)
	wg.Wait()

	ix := &Index{Defines: map[string][]string{}, Files: map[string]*Record{}}
	for i, rel := range sources {
		if problems[i] != "" {
			ix.Unresolved = append(ix.Unresolved, Unresolved{rel, problems[i]})
			continue
		}
		rec := recs[i]
		for _, s := range rec.Symbols {
			if _, ok := ix.Defines[s.Name]; !ok {
				ix.Names = append(ix.Names, s.Name)
			}
			ix.Defines[s.Name] = append(ix.Defines[s.Name], rel)
		}
		for _, c := range rec.Calls {
			ix.Refs = append(ix.Refs, Ref{rel, c.Name, c.Kind})
		}
		for _, w := range rec.Unresolved {
			ix.Unresolved = append(ix.Unresolved, Unresolved{rel, w})
		}
		ix.Files[rel] = rec
	}
	if r.base == nil && len(ix.Files) > 0 && (moved.Load() > 0 || len(was) != len(ix.Files)) {
		// The cache is disposable: an answer derived and not kept is still
		// the answer, and the next query derives it again. A repository over
		// another is for one piece of work, and keeps none.
		_ = r.writeCache(ix.Files)
	}
	return ix, nil
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func (r *Repo) writeCache(files map[string]*Record) error {
	var b bytes.Buffer
	if err := gob.NewEncoder(&b).Encode(files); err != nil {
		return err
	}
	return atomicfile.Write(r.CacheFile(), b.Bytes(), 0o644)
}

// Refresh derives again what moved and nothing else, and says what that was.
func (r *Repo) Refresh() (rederived []string, total int, err error) {
	was, how := r.Cached(), reader.Derivation()
	for _, rel := range r.Sources() {
		src, err := os.ReadFile(r.abs(rel))
		if keep := was[rel]; err == nil && keep != nil && keep.Digest == digestOf(src) && keep.ReadBy == how {
			continue
		}
		rederived = append(rederived, rel)
	}
	_, err = r.Index()
	return rederived, len(r.Sources()), err
}
