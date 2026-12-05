package estate

import (
	"context"
	"sync"

	"github.com/igannytskyi/iflow/internal/estate/reader"
)

// Local answers the gate's questions from the estate on disk, one Repo per
// root. A repository is looked at again whenever it is asked of — its
// files' sizes and modification times, which costs no reading — and seen
// anew only when they have moved, taking from the last sight what was
// derived of every file that has not: a long-lived service answers of the
// estate as it stands, not as it stood when first asked. Questions asked
// under one look (OneLook) are answered of one sight. It is safe for
// concurrent use: changes checked side by side share the index of the
// repository they are carried against.
type Local struct {
	mu    sync.Mutex
	repos map[string]*seen
}

// seen is a repository as last looked at.
type seen struct {
	repo *Repo
	sig  string
}

// NewLocal returns an estate read from disk.
func NewLocal() *Local { return &Local{repos: map[string]*seen{}} }

// Repo returns the repository at root as it stands now.
func (l *Local) Repo(root string) *Repo {
	l.mu.Lock()
	defer l.mu.Unlock()
	was := l.repos[root]
	now := Open(root)
	if was != nil {
		// This sight takes from the last; the one before that is let go.
		was.repo.setPrior(nil)
		now.setPrior(was.repo)
	}
	sig, stable := now.signature()
	if was != nil && stable && sig == was.sig {
		return was.repo
	}
	if !stable {
		sig = "" // a file written too recently to say: looked at again next time
	}
	l.repos[root] = &seen{repo: now, sig: sig}
	return now
}

// OneLook is ctx under which every question asked of a Local is answered
// of one sight of each repository: the questions of one judgement are
// asked of one estate, and are not each worth a look at its files.
func OneLook(ctx context.Context) context.Context {
	return context.WithValue(ctx, lookKey{}, &look{repos: map[string]*Repo{}})
}

type lookKey struct{}

// look is the repositories seen under one OneLook.
type look struct {
	mu    sync.Mutex
	repos map[string]*Repo
}

// repo is the repository at root as seen under ctx's look, if it has one,
// or as it stands now.
func (l *Local) repo(ctx context.Context, root string) *Repo {
	lk, ok := ctx.Value(lookKey{}).(*look)
	if !ok {
		return l.Repo(root)
	}
	lk.mu.Lock()
	defer lk.mu.Unlock()
	r, ok := lk.repos[root]
	if !ok {
		r = l.Repo(root)
		lk.repos[root] = r
	}
	return r
}

// Affects implements Estate.
func (l *Local) Affects(ctx context.Context, root string, paths []string) ([]Reach, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rows, err := l.repo(ctx, root).Affects(paths)
	return reaches(rows), err
}

// NamedBy implements Estate.
func (l *Local) NamedBy(ctx context.Context, root string, paths []string) ([]Reach, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rows, err := l.repo(ctx, root).NamedBy(paths)
	return reaches(rows), err
}

func reaches(rows []Reached) []Reach {
	out := make([]Reach, len(rows))
	for i, r := range rows {
		out[i] = Reach{File: r.File, Confidence: r.Confidence}
	}
	return out
}

// Regions implements Estate.
func (l *Local) Regions(ctx context.Context, root string) ([]Region, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rows, err := l.repo(ctx, root).EveryRegion()
	out := make([]Region, len(rows))
	for i, r := range rows {
		out[i] = Region{Path: r.Region, Verdict: r.Verdict, TestGround: r.TestGround}
	}
	return out, err
}

// Corrections implements Estate.
func (l *Local) Corrections(ctx context.Context, root string) ([]Correction, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var out []Correction
	for _, c := range l.repo(ctx, root).Corrections() {
		out = append(out, Correction{By: c.By})
	}
	return out, nil
}

// Readable implements Estate.
func (l *Local) Readable(_ context.Context, path string) (bool, error) {
	return reader.Readable(path), nil
}
