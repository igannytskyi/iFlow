package service

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// What a candidate changed is set against how each file stood before the
// change: as the admission kept it, as absent where it kept that, and, where
// it kept nothing, as the estate holds it — until the change has landed,
// when how the file stood is not known and is not guessed.
func TestADiffIsSetAgainstThePriorState(t *testing.T) {
	estate := t.TempDir()
	dir := filepath.Join(estate, "changes", "x")
	write := func(rel, text string) {
		t.Helper()
		p := filepath.Join(estate, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	files := "changes/x/candidates/CA-001-01/files/"
	write("changes/x/baseline/kept.go.before", "a\nb\n")
	write(files+"kept.go", "a\nc\n")
	write("changes/x/baseline/made.go.absent", "")
	write(files+"made.go", "new\n")
	write("other.go", "one\n")
	write(files+"other.go", "one\ntwo\n")
	write(files+"CHANGES", "kept.go made.go other.go\n")

	byPath := func() map[string]protocol.FileDiff {
		t.Helper()
		got, err := diff(protocol.TraceParams{Dir: dir, Candidate: "CA-001-01"})
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]protocol.FileDiff{}
		for _, f := range got {
			out[f.Path] = f
		}
		return out
	}
	got := byPath()
	if len(got) != 3 {
		t.Fatalf("the diff names %d files, not 3: %v", len(got), got)
	}
	if f := got["kept.go"]; f.Added != 1 || f.Removed != 1 || f.New || !strings.Contains(f.Unified, "-b\n+c") {
		t.Errorf("a file the admission kept is not set against it: %+v", f)
	}
	if f := got["made.go"]; !f.New || f.Added != 1 || f.Removed != 0 {
		t.Errorf("a file the change made is not new: %+v", f)
	}
	if f := got["other.go"]; f.Added != 1 || f.Removed != 0 || f.Unrecorded {
		t.Errorf("a file kept nowhere is not set against the estate: %+v", f)
	}

	write("changes/x/06-landing.json", "{}")
	if f := byPath()["other.go"]; !f.Unrecorded || f.Unified != "" {
		t.Errorf("once landed, a file kept nowhere is set against what the change made: %+v", f)
	}

	if _, err := diff(protocol.TraceParams{Dir: dir, Candidate: "../x"}); err == nil {
		t.Error("a candidate named by a path was read")
	}
}

// writeFile writes text at rel under root, making the folders above it.
func writeFile(t *testing.T, root, rel, text string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// mkdirAll makes the folder rel under root.
func mkdirAll(t *testing.T, root, rel string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(rel)), 0o755); err != nil {
		t.Fatal(err)
	}
}

// readChangeDiff is the whole diff of the change in dir, or a failure.
func readChangeDiff(t *testing.T, dir string) []protocol.FileDiff {
	t.Helper()
	got, err := ChangeDiff(dir)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// byPath is the whole diff of the change in dir, by path.
func byPath(t *testing.T, dir string) map[string]protocol.FileDiff {
	t.Helper()
	out := map[string]protocol.FileDiff{}
	for _, f := range readChangeDiff(t, dir) {
		out[f.Path] = f
	}
	return out
}

// changeWithCandidates builds a change folder whose three candidates touch
// several paths, and returns the estate root and the change folder.
func changeWithCandidates(t *testing.T) (estate, dir string) {
	t.Helper()
	estate = t.TempDir()
	dir = filepath.Join(estate, "changes", "x")
	writeFile(t, estate, "changes/x/baseline/twice.go.before", "zero\n")
	writeFile(t, estate, "changes/x/baseline/gone.go.before", "a\nb\n")
	writeFile(t, estate, "changes/x/baseline/back.go.before", "old\n")
	writeFile(t, estate, "changes/x/baseline/absent.go.absent", "")
	writeFile(t, estate, "changes/x/baseline/kept.go.before", "a\nb\n")
	writeFile(t, estate, "estate.go", "one\n")
	writeFile(t, estate, "landed.go", "one\n")

	writeFile(t, estate, "changes/x/candidates/CA-001-01/files/twice.go", "one\n")
	writeFile(t, estate, "changes/x/candidates/CA-001-01/files/absent.go", "x\ny\n")
	writeFile(t, estate, "changes/x/candidates/CA-001-01/files/kept.go", "a\nc\n")
	writeFile(t, estate, "changes/x/candidates/CA-001-01/files/estate.go", "one\ntwo\n")
	writeFile(t, estate, "changes/x/candidates/CA-001-01/files/landed.go", "one\ntwo\n")
	writeFile(t, estate, "changes/x/candidates/CA-001-01/CHANGES",
		"changed twice.go\n"+
			"deleted gone.go\n"+
			"deleted back.go\n"+
			"changed absent.go\n"+
			"changed kept.go\n"+
			"changed estate.go\n"+
			"changed landed.go\n")

	writeFile(t, estate, "changes/x/candidates/CA-001-02/files/twice.go", "two\n")
	writeFile(t, estate, "changes/x/candidates/CA-001-02/files/back.go", "new\n")
	writeFile(t, estate, "changes/x/candidates/CA-001-02/CHANGES", "changed twice.go\nchanged back.go\n")

	writeFile(t, estate, "changes/x/candidates/CA-001-03/files/twice.go", "three\n")
	writeFile(t, estate, "changes/x/candidates/CA-001-03/CHANGES", "changed twice.go\n")
	return estate, dir
}

// The whole diff names every path the candidates touched exactly once, sorted
// by path, and shows a path several candidates touched at the later content.
func TestChangeDiffNamesEveryPathOnceAtTheLaterContent(t *testing.T) {
	_, dir := changeWithCandidates(t)
	got := readChangeDiff(t, dir)

	paths := make([]string, len(got))
	for i, f := range got {
		paths[i] = f.Path
	}
	sortedPaths := slices.Clone(paths)
	slices.Sort(sortedPaths)
	distinct := map[string]bool{}
	for _, p := range paths {
		distinct[p] = true
	}
	if !slices.IsSorted(paths) || !slices.Equal(paths, sortedPaths) || len(got) != len(distinct) || len(got) != 7 {
		t.Errorf("the whole diff does not name each path once, sorted by path: %v", paths)
	}

	byPath := byPath(t, dir)

	twice, ok := byPath["twice.go"]
	if !ok {
		t.Fatal("the whole diff names no path three candidates changed (CR-065-03)")
	}
	if !strings.Contains(twice.Unified, "+three") {
		t.Errorf("the whole diff does not show the last candidate's content (CR-065-03): %q", twice.Unified)
	}
	if strings.Contains(twice.Unified, "+two") {
		t.Errorf("the whole diff shows an earlier candidate's content (CR-065-03): %q", twice.Unified)
	}
	if twice.Added != 1 || twice.Removed != 1 {
		t.Errorf("the counts are not the difference against the prior state (CR-065-03): added %d, removed %d", twice.Added, twice.Removed)
	}

	back, ok := byPath["back.go"]
	if !ok {
		t.Fatal("the whole diff names no path one candidate deleted and a later one made again (CR-065-03)")
	}
	if !strings.Contains(back.Unified, "-old") || !strings.Contains(back.Unified, "+new") {
		t.Errorf("a path deleted and made again is not shown at its final content (CR-065-03): %q", back.Unified)
	}
	if back.Added != 1 || back.Removed != 1 || back.New {
		t.Errorf("a path deleted and made again does not carry the counts against the prior state (CR-065-03): %+v", back)
	}
}

// A path a candidate deleted, with no later candidate restoring it, is shown
// with every line it held before marked removed; a path the change created is
// marked new with its added count.
func TestChangeDiffShowsDeletedAndCreatedPaths(t *testing.T) {
	_, dir := changeWithCandidates(t)
	got := byPath(t, dir)

	gone, ok := got["gone.go"]
	if !ok {
		t.Fatal("the whole diff names no deleted path (CR-065-04)")
	}
	if gone.Added != 0 {
		t.Errorf("a deleted path has %d added lines, not zero (CR-065-04)", gone.Added)
	}
	if gone.Removed != 2 {
		t.Errorf("a deleted path has %d removed lines, not the 2 its prior state held (CR-065-04)", gone.Removed)
	}
	if gone.New {
		t.Errorf("a deleted path is marked new (CR-065-04)")
	}
	removed := 0
	for _, line := range strings.Split(strings.TrimRight(gone.Unified, "\n"), "\n") {
		if line == "" || strings.HasPrefix(line, "@@") || strings.HasPrefix(line, "---") || strings.HasPrefix(line, "+++") {
			continue
		}
		if !strings.HasPrefix(line, "-") {
			t.Errorf("a deleted path shows a line not marked removed (CR-065-04): %q", line)
		}
		removed++
	}
	if removed != 2 {
		t.Errorf("a deleted path shows %d removed lines, not the 2 its prior state held (CR-065-04): %q", removed, gone.Unified)
	}

	absent, ok := got["absent.go"]
	if !ok {
		t.Fatal("the whole diff names no created path (CR-065-04)")
	}
	if !absent.New {
		t.Errorf("a file the change created is not marked new (CR-065-04)")
	}
	if absent.Added != 2 || absent.Removed != 0 {
		t.Errorf("a file the change created has %d added and %d removed lines, not 2 and 0 (CR-065-04)", absent.Added, absent.Removed)
	}
}

// Each entry is set against how its file stood before the change: the kept
// baseline, the kept-absent mark, the estate while unlanded, and, once landed
// with nothing kept, a prior state said not to be known.
func TestChangeDiffIsSetAgainstThePriorStateAndUnrecordedOnceLanded(t *testing.T) {
	estate, dir := changeWithCandidates(t)
	got := byPath(t, dir)

	kept := got["kept.go"]
	if !strings.Contains(kept.Unified, "-b") || !strings.Contains(kept.Unified, "+c") || kept.Added != 1 || kept.Removed != 1 || kept.New {
		t.Errorf("a file the admission kept is not set against what it kept (CR-065-05): %+v", kept)
	}

	absent := got["absent.go"]
	if !absent.New || absent.Added != 2 || absent.Removed != 0 {
		t.Errorf("a file the admission kept as absent is not marked new with its lines (CR-065-05): %+v", absent)
	}

	estateEntry := got["estate.go"]
	if estateEntry.Unrecorded || estateEntry.Added != 1 || estateEntry.Removed != 0 {
		t.Errorf("a file kept nowhere is not set against the estate while unlanded (CR-065-05): %+v", estateEntry)
	}

	landedBefore := got["landed.go"]
	if landedBefore.Unrecorded || landedBefore.Added != 1 || landedBefore.Removed != 0 {
		t.Errorf("a file kept nowhere is not set against the estate while unlanded (CR-065-05): %+v", landedBefore)
	}

	writeFile(t, estate, "changes/x/06-landing.json", "{}")
	after := byPath(t, dir)
	landed := after["landed.go"]
	if !landed.Unrecorded || landed.Unified != "" || landed.Added != 0 || landed.Removed != 0 {
		t.Errorf("once landed with nothing kept, a file's prior state is not said unknown and its lines shown (CR-065-05): %+v", landed)
	}
}

// A candidate with no listing names the files kept under its files/ folder.
func TestChangeDiffReadsFilesWhenAListingIsAbsent(t *testing.T) {
	estate := t.TempDir()
	dir := filepath.Join(estate, "changes", "x")
	writeFile(t, estate, "changes/x/candidates/CA-001-01/files/a.go", "a\n")
	got, err := ChangeDiff(dir)
	if err != nil {
		t.Fatalf("a candidate with no listing failed to read (CR-065-03): %v", err)
	}
	if len(got) != 1 || got[0].Path != "a.go" {
		t.Errorf("a candidate with no listing does not name the one file it kept (CR-065-03): %v", got)
	}
}

// A change whose candidates exist but changed no file answers an empty
// reading, whether the listing is empty or the candidate kept nothing at all.
func TestChangeDiffAnswersNothingForAChangeThatChangedNoFile(t *testing.T) {
	estate := t.TempDir()
	dir := filepath.Join(estate, "changes", "x")
	writeFile(t, estate, "changes/x/candidates/CA-001-01/CHANGES", "")
	mkdirAll(t, estate, "changes/x/candidates/CA-001-01/files")
	got, err := ChangeDiff(dir)
	if err != nil {
		t.Fatalf("a change whose candidates changed nothing failed to read (CR-065-06): %v", err)
	}
	if len(got) != 0 {
		t.Errorf("a change whose candidate listing is empty names %d paths (CR-065-06): %v", len(got), got)
	}

	estate = t.TempDir()
	dir = filepath.Join(estate, "changes", "x")
	mkdirAll(t, estate, "changes/x/candidates/CA-001-01")
	got, err = ChangeDiff(dir)
	if err != nil {
		t.Fatalf("a candidate with neither a listing nor files failed to read (CR-065-06): %v", err)
	}
	if len(got) != 0 {
		t.Errorf("a candidate with neither a listing nor files names %d paths (CR-065-06): %v", len(got), got)
	}
}

// A file a candidate's listing names but the candidate does not keep fails the
// whole reading, with no partial slice beside the failure.
func TestChangeDiffFailsWholeWhenACandidateCannotBeRead(t *testing.T) {
	estate := t.TempDir()
	dir := filepath.Join(estate, "changes", "x")
	writeFile(t, estate, "changes/x/candidates/CA-001-01/CHANGES", "changed gone.go\n")
	mkdirAll(t, estate, "changes/x/candidates/CA-001-01/files")
	got, err := ChangeDiff(dir)
	if err == nil {
		t.Errorf("a change whose candidate cannot be read was read (CR-065-07): %v", got)
	}
	if got != nil {
		t.Errorf("a change whose candidate cannot be read answered entries beside the failure (CR-065-07): %v", got)
	}
}

// A path taken from a candidate's listing is never resolved outside the change
// folder: a listing naming a relative escape or an absolute path fails whole.
func TestChangeDiffRefusesAPathFromADocumentThatEscapesTheChangeFolder(t *testing.T) {
	for _, path := range []string{"../outside.go", "/outside.go"} {
		estate := t.TempDir()
		dir := filepath.Join(estate, "changes", "x")
		writeFile(t, estate, "changes/x/candidates/CA-001-01/CHANGES", "changed "+path+"\n")
		mkdirAll(t, estate, "changes/x/candidates/CA-001-01/files")
		got, err := ChangeDiff(dir)
		if err == nil || got != nil {
			t.Errorf("a path from a document was resolved outside the change folder: %q answered %v, %v", path, got, err)
		}
	}
}
