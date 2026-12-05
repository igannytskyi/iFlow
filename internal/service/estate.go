package service

import (
	"errors"
	"os"
	"path/filepath"
	"slices"

	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// estateFacts is what the estate model says of the project at root as a
// whole, read when a screen asks, since reading an estate takes time a
// frame does not have.
func (s *Service) estateFacts(root string) (protocol.EstateFacts, error) {
	if s.estate == nil {
		return protocol.EstateFacts{}, errors.New("no estate model is configured")
	}
	repo := s.estate.Repo(root)
	ix, err := repo.Index()
	if err != nil {
		return protocol.EstateFacts{}, err
	}
	f := protocol.EstateFacts{Files: len(ix.Files), Names: len(ix.Names), Refs: len(ix.Refs)}
	for _, rel := range repo.Sources() {
		src := protocol.SourceFile{Path: rel}
		if rec := ix.Files[rel]; rec != nil {
			for _, sym := range rec.Symbols {
				if !slices.Contains(src.Defines, sym.Name) {
					src.Defines = append(src.Defines, sym.Name)
				}
			}
		}
		f.Sources = append(f.Sources, src)
	}
	if st, err := os.Stat(filepath.Join(repo.Home(), "index.json")); err == nil {
		f.IndexedAt = st.ModTime()
	}
	if regions, err := repo.EveryRegion(); err == nil {
		for _, g := range regions {
			f.Regions = append(f.Regions, protocol.Region{Path: g.Region, Symbols: g.Symbols, Named: g.Named,
				Share: g.Share, TestGround: g.TestGround, Verdict: g.Verdict})
			if g.Verdict == "unclaimed" && !g.TestGround {
				f.Unwatched++
			}
		}
	}
	for _, c := range repo.Corrections() {
		f.Corrections = append(f.Corrections, protocol.Correction{At: c.At, From: c.From, To: c.To, Why: c.Why})
	}
	return f, nil
}
