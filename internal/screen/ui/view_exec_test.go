package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/method/meta"
	"github.com/igannytskyi/iflow/internal/screen/workspace"
	"github.com/igannytskyi/iflow/internal/service"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// candidateChange opens the example project, waits for the gate to check
// its changes, and puts on view the change that has carried at least one
// candidate. No such change, no test: the estate's tests skip the same way.
func candidateChange(t *testing.T, u *UI) (*project, *workspace.Change) {
	t.Helper()
	p := u.cur
	if p == nil {
		t.Skip("the example carries no candidate")
	}
	waitFor(t, "the gate", func() bool { return p.checkedCount() == len(p.ws.Changes) })
	for _, c := range p.ws.Changes {
		if !c.Change.Has(artifact.Execution) {
			continue
		}
		if ex := c.Change.Meta.Execution; ex != nil && len(ex.Candidates) > 0 {
			held(p).show(c.Change.Dir, c)
			return p, c
		}
	}
	t.Skip("the example carries no candidate")
	return nil, nil
}

// diffItemsOf is the Diff items a change lists in one area.
func diffItemsOf(c *workspace.Change, area int) []*workspace.Item {
	var out []*workspace.Item
	for _, it := range c.InArea(area) {
		if it.Kind == "Diff" {
			out = append(out, it)
		}
	}
	return out
}

// artifactWindowOf counts the artifact windows the project holds and answers
// what the last of them shows.
func artifactWindowOf(u *UI, p *project) (int, *workspace.Item) {
	n, last := 0, (*workspace.Item)(nil)
	for _, l := range u.windowsOf(p).root.leaves() {
		if l.kind == winArtifact {
			n++
			last = l.item
		}
	}
	return n, last
}

// A change that has carried candidates lists exactly one Diff item, named
// "All files changed", in the landing phase and in no other; a change with
// none lists none.
func TestAChangeListsTheWholeDiffOnce(t *testing.T) {
	u := testUI(t, nil, exampleDir(t))
	_, c := candidateChange(t, u)

	for n := 1; n <= 9; n++ {
		got := diffItemsOf(c, n)
		if n == 6 {
			if len(got) != 1 {
				t.Fatalf("CR-065-01: the landing phase (6) lists %d Diff items, want exactly one", len(got))
			}
			it := got[0]
			if it.ID != "All files changed" {
				t.Errorf("CR-065-01: the Diff item is named %q, want %q", it.ID, "All files changed")
			}
			if it.Stage != artifact.Landing {
				t.Errorf("CR-065-01: the Diff item stands at stage %v, want landing", it.Stage)
			}
			continue
		}
		if len(got) != 0 {
			t.Errorf("CR-065-01: area %d lists %d Diff items, want none", n, len(got))
		}
	}

	// A change whose metadata holds candidates, built beside the example:
	// exactly one Diff item, at the landing phase only.
	one := workspace.Build(&artifact.Change{Dir: t.TempDir(), Meta: c.Change.Meta})
	if got := diffItemsOf(one, 6); len(got) != 1 {
		t.Errorf("CR-065-01: a change with a candidate lists %d Diff items in the landing phase, want one", len(got))
	}
	for n := 1; n <= 9; n++ {
		if n == 6 {
			continue
		}
		if got := diffItemsOf(one, n); len(got) != 0 {
			t.Errorf("CR-065-01: a change with a candidate lists %d Diff items in area %d, want none", len(got), n)
		}
	}

	// A change with no candidate lists none, wherever it stands.
	none := []struct {
		label string
		c     *workspace.Change
	}{
		{"a change with no execution document", workspace.Build(&artifact.Change{Dir: t.TempDir()})},
		{"a change whose execution document holds no candidate", workspace.Build(&artifact.Change{Dir: t.TempDir(), Meta: artifact.Meta{Execution: &meta.Execution{}}})},
	}
	for _, nc := range none {
		for n := 1; n <= 9; n++ {
			if got := diffItemsOf(nc.c, n); len(got) != 0 {
				t.Errorf("CR-065-01: %s lists %d Diff items in area %d, want none", nc.label, len(got), n)
			}
		}
	}
}

// A click on the whole change's diff puts it in the one artifact window; a
// click on another artifact afterwards replaces what that window shows, and
// no second artifact window is opened.
func TestTheWholeDiffOpensInTheOneArtifactWindow(t *testing.T) {
	u := testUI(t, nil, exampleDir(t))
	p, c := candidateChange(t, u)
	// The item clicked is the change on view: the landing phase laid its row
	// for the change the test opened.
	if s, ok := p.shownOf(); !ok || changeOf(p, s) != c {
		t.Fatalf("CR-065-02: the change on view is not the one whose Diff item is clicked")
	}
	p.area = 6
	draw(u)
	diff := diffItemsOf(c, 6)
	if len(diff) != 1 {
		t.Fatalf("CR-065-02: the landing phase lists %d Diff items, want one", len(diff))
	}
	it := diff[0]
	u.clicks.of("item/" + p.path + "/" + it.Kind + "/" + it.ID).Click()
	draw(u)
	found, heldItem := artifactWindowOf(u, p)
	if found != 1 {
		t.Fatalf("CR-065-02: clicking the whole change's diff left %d artifact windows, want one", found)
	}
	if heldItem != it {
		t.Errorf("CR-065-02: the artifact window shows %v, want the whole change's diff", heldItem)
	}

	// Another artifact of the same change: a Diff-adjacent item of the
	// landing phase, or a Verdict of the phase before it.
	var second *workspace.Item
	for _, cand := range c.InArea(6) {
		if cand.Kind != "Diff" {
			second = cand
			break
		}
	}
	if second == nil {
		p.area = 5
		for _, cand := range c.InArea(5) {
			if cand.Kind == "Verdict" {
				second = cand
				break
			}
		}
	}
	if second == nil {
		t.Fatal("CR-065-02: the change has no second artifact to click")
	}
	draw(u)
	u.clicks.of("item/" + p.path + "/" + second.Kind + "/" + second.ID).Click()
	draw(u)
	found, heldItem = artifactWindowOf(u, p)
	if found != 1 {
		t.Fatalf("CR-065-02: clicking another artifact left %d artifact windows, want one", found)
	}
	if heldItem != second {
		t.Errorf("CR-065-02: the one artifact window shows %v, want the second artifact", heldItem)
	}

	// CR-065-07: the frame draws with the diff reading in place and returns.
	draw(u)
}

// The two lines a reading that draws no diff is shown as. The empty
// reading: a change whose candidate changed no file shows one line saying
// so, rather than an empty body.
func TestTheWholeDiffsTwoLinesEmptyReading(t *testing.T) {
	{
		dir := t.TempDir()
		cand := filepath.Join(dir, "candidates", "CA-001-01")
		if err := os.MkdirAll(filepath.Join(cand, "files"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(cand, "CHANGES"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		files, err := service.ChangeDiff(dir)
		if err != nil {
			t.Fatalf("CR-065-06: a candidate that changed nothing was read as an error: %v", err)
		}
		if len(files) != 0 {
			t.Errorf("CR-065-06: a candidate that changed nothing answered %d file diffs, want none", len(files))
		}
		if got := changeDiffMessage(files, err); got != changeChangedNoFile {
			t.Errorf("CR-065-06: a change that changed no file is shown as %q, want %q", got, changeChangedNoFile)
		}
		if !strings.Contains(changeChangedNoFile, "changed no file") {
			t.Errorf("CR-065-06: the line %q does not say the change changed no file", changeChangedNoFile)
		}
		u := testUI(t, nil)
		if got := u.diffOfAll(nil, workspace.Build(&artifact.Change{Dir: dir})); len(got) != 1 {
			t.Errorf("CR-065-06: the window draws %d rows for a change that changed no file, want one faint line", len(got))
		}
		// A reading with files is drawn as the diff itself, not as one line:
		// the seam cannot claim a line where the diff is drawn.
		if got := changeDiffMessage([]protocol.FileDiff{{Path: "a.go"}}, nil); got != "" {
			t.Errorf("CR-065-06: a reading with files is shown as the line %q, want no line", got)
		}
	}
}

// The failure: a change whose candidate cannot be read still draws, and its
// window body is one line saying the change's diff could not be read.
func TestTheWholeDiffsTwoLinesTheFailure(t *testing.T) {
	{
		dir := t.TempDir()
		cand := filepath.Join(dir, "candidates", "CA-001-01")
		if err := os.MkdirAll(filepath.Join(cand, "files"), 0o755); err != nil {
			t.Fatal(err)
		}
		// The listing names a file the candidate did not keep: reading the
		// whole diff must fail rather than skip it.
		if err := os.WriteFile(filepath.Join(cand, "CHANGES"), []byte("changed gone.go\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		files, err := service.ChangeDiff(dir)
		if err == nil {
			t.Fatalf("CR-065-07: a listing naming an absent file was read without an error: %v", files)
		}
		if got := changeDiffMessage(nil, err); got != changeDiffUnread {
			t.Errorf("CR-065-07: a change whose candidate cannot be read is shown as %q, want %q", got, changeDiffUnread)
		}
		if !strings.Contains(changeDiffUnread, "could not be read") {
			t.Errorf("CR-065-07: the line %q does not say the change's diff could not be read", changeDiffUnread)
		}
		u := testUI(t, nil, exampleDir(t))
		if got := u.diffOfAll(nil, workspace.Build(&artifact.Change{Dir: dir})); len(got) != 1 {
			t.Errorf("CR-065-07: the window draws %d rows for a change whose candidate cannot be read, want one line", len(got))
		}
		// CR-065-07: the frame draws with the reading in place. The drawn
		// pixels are not read here: the line's selection is judged through
		// changeDiffMessage and its wording affirmed by the person under
		// CR-065-08.
		draw(u)
	}
}
