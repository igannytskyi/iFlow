package workspace

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

func write(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestBuildFindsObjectsAndLinks(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "changes", "c")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, dir, "00-intent.md", "| Field | Value |\n|---|---|\n| Id | INT-001 |\n| Statement | it holds |\n")
	write(t, dir, "01-specification.md", "| Field | Value |\n|---|---|\n| Id | SPEC-001 |\n| Intent | INT-001 |\n\n"+
		"| Id | Criterion | When | Then | Plan | Procedure | Required evidence | Threshold |\n|---|---|---|---|---|---|---|---|\n"+
		"| CR-001-01 | it holds | always | it is so | not-required | machine | test-run | so |\n")
	write(t, dir, "05-assurance.md", "| Id | Unit | Criterion | Outcome | Evidence | State | Window | Baseline |\n|---|---|---|---|---|---|---|---|\n"+
		"| VE-001-01 | WU-001-01 | CR-001-01 | met | EV-001-01-01 | settled | | |\n")
	c, err := artifact.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	wc := Build(c)
	for id, kind := range map[string]string{"INT-001": "Intent", "SPEC-001": "Specification", "CR-001-01": "Criterion", "VE-001-01": "Verdict"} {
		it := wc.Item(id)
		if it == nil || it.Kind != kind {
			t.Errorf("%s: got %+v, want a %s", id, it, kind)
		}
	}
	if got := wc.Item("CR-001-01").Area; got != 1 {
		t.Errorf("criterion area = %d, want 1", got)
	}
	linked := false
	for _, l := range wc.Links() {
		if l[0].ID == "VE-001-01" && l[1].ID == "CR-001-01" {
			linked = true
		}
	}
	if !linked {
		t.Error("the verdict is not linked to the criterion it judges")
	}
	wc.attach(protocol.Report{Findings: []protocol.Finding{
		{Rule: "R3", Message: "VE-001-01 is met on non-independent EV-001-01-01"},
		{Rule: "B4", Message: "no record.md — crossings are not recorded"},
	}})
	if n := len(wc.Item("VE-001-01").Findings); n != 1 {
		t.Errorf("verdict findings = %d, want 1", n)
	}
	if n := len(wc.General); n != 1 {
		t.Errorf("general findings = %d, want 1", n)
	}
}

// A change that landed or was closed is not asked of the gate again: it
// was judged as it crossed each boundary. One still open is, and every
// change is answered.
func TestOnlyChangesStillOpenAreChecked(t *testing.T) {
	root := filepath.Join(t.TempDir(), "changes")
	change := func(name string, crossings ...string) {
		dir := filepath.Join(root, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		write(t, dir, "00-intent.md", "| Field | Value |\n|---|---|\n| Id | INT-001 |\n| Statement | it holds |\n")
		if slices.Contains(crossings, "landing") {
			write(t, dir, "06-landing.md", "# Landing — "+name+"\n")
		}
		var rec string
		for i, c := range crossings {
			area := ""
			if c == "stopped" {
				area = `,"area":6`
			}
			rec += fmt.Sprintf(`{"n":%d,"at":"2026-12-01","stage":%q,"object":"INT-001","note":"n"%s}`+"\n", i+1, c, area)
		}
		write(t, dir, "record.jsonl", rec)
	}
	change("landed", "intent", "landing")
	change("closed", "intent", "closed")
	change("open", "intent")
	change("stopped", "intent", "landing", "stopped")
	ws, err := Open(nil, root)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var asked []string
	answered := 0
	ws.Check(context.Background(), func(_ context.Context, dir string) (protocol.Report, error) {
		mu.Lock()
		defer mu.Unlock()
		asked = append(asked, filepath.Base(dir))
		return protocol.Report{}, nil
	}, 2, func(*Change) {
		mu.Lock()
		answered++
		mu.Unlock()
	})
	slices.Sort(asked)
	if !slices.Equal(asked, []string{"open", "stopped"}) {
		t.Errorf("the gate was asked of %v", asked)
	}
	if answered != len(ws.Changes) {
		t.Errorf("%d of %d changes answered", answered, len(ws.Changes))
	}
}

const intentDoc = "| Field | Value |\n|---|---|\n| Id | INT-001 |\n| Statement | it holds |\n"

// makeChangeFolder writes one change folder under root the way the example test
// writes one: an intent document naming the change. A folder meant not to read
// also holds one later stage document that cannot be read as that document. It
// returns the folder and, when broken, the reason the folder itself gives — the
// disk's own error, never empty.
func makeChangeFolder(t *testing.T, root, name string, broken bool) (string, string) {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, dir, "00-intent.md", intentDoc)
	if broken {
		// A stage document whose JSON path is a folder, not a file, cannot be
		// read as that document; the error names the document.
		if err := os.MkdirAll(artifact.JSONFile(dir, artifact.Specification), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	_, err := artifact.LoadFrom(artifact.Disk, dir)
	if broken {
		if err == nil {
			t.Fatalf("the change folder %q was meant not to read, but it read", name)
		}
		return dir, err.Error()
	}
	if err != nil {
		t.Fatalf("the change folder %q failed to read: %v", name, err)
	}
	return dir, ""
}

// namedChange is the change a folder named name became, or nil.
func namedChange(ws *Workspace, name string) *Change {
	for _, c := range ws.Changes {
		if c.Name() == name {
			return c
		}
	}
	return nil
}

// A change folder a document of which cannot be read does not make opening the
// project fail: a workspace is returned with no error.
func TestOpeningAProjectWhoseChangeWillNotReadDoesNotFail(t *testing.T) {
	root := filepath.Join(t.TempDir(), "changes")
	makeChangeFolder(t, root, "broken", true)
	ws, err := Open(nil, root)
	if err != nil {
		t.Fatalf("opening a project whose change will not read failed: %v", err)
	}
	if ws == nil {
		t.Fatal("opening a project whose change will not read returned no workspace")
	}
}

// Every change folder of the project is listed even when one of them will not
// read: none is lost.
func TestEveryChangeIsListedWhenOneWillNotRead(t *testing.T) {
	root := filepath.Join(t.TempDir(), "changes")
	makeChangeFolder(t, root, "alpha", false)
	makeChangeFolder(t, root, "broken", true)
	makeChangeFolder(t, root, "gamma", false)
	ws, err := Open(nil, root)
	if err != nil {
		t.Fatalf("opening a project of three changes, one broken, failed: %v", err)
	}
	var got []string
	for _, c := range ws.Changes {
		got = append(got, c.Name())
	}
	slices.Sort(got)
	want := []string{"alpha", "broken", "gamma"}
	if !slices.Equal(got, want) {
		t.Errorf("the changes are %v, want %v", got, want)
	}
}

// A change that will not read is marked unreadable, carrying the error's own
// text as its reason, in place of the objects it would have carried.
func TestAChangeThatWillNotReadCarriesItsReason(t *testing.T) {
	root := filepath.Join(t.TempDir(), "changes")
	_, reason := makeChangeFolder(t, root, "broken", true)
	ws, err := Open(nil, root)
	if err != nil {
		t.Fatalf("opening a project whose change will not read failed: %v", err)
	}
	c := namedChange(ws, "broken")
	if c == nil {
		t.Fatal("the change that will not read is not listed")
	}
	if c.Unreadable == "" {
		t.Error("the change that will not read carries no reason")
	}
	if !strings.Contains(c.Unreadable, reason) {
		t.Errorf("the reason %q does not carry the error %q", c.Unreadable, reason)
	}
	if len(c.Items) != 0 {
		t.Errorf("the change that will not read carries %d objects, want none", len(c.Items))
	}
}

// A change that reads beside one that will not read keeps its objects, its
// record and its gate answer; the one that will not read is not asked of the
// gate.
func TestTheChangeThatReadsIsStillReadAndChecked(t *testing.T) {
	root := filepath.Join(t.TempDir(), "changes")
	readable, _ := makeChangeFolder(t, root, "readable", false)
	write(t, readable, "record.jsonl", `{"n":1,"at":"2026-12-01","stage":"intent","object":"INT-001","note":"n"}`+"\n")
	makeChangeFolder(t, root, "broken", true)
	ws, err := Open(nil, root)
	if err != nil {
		t.Fatalf("opening a project of a readable and a broken change failed: %v", err)
	}
	c := namedChange(ws, "readable")
	if c == nil {
		t.Fatal("the change that reads is not listed")
	}
	if c.Unreadable != "" {
		t.Errorf("the change that reads is marked unreadable: %q", c.Unreadable)
	}
	if it := c.Item("INT-001"); it == nil {
		t.Error("the change that reads carries no intent object")
	}
	if len(c.Items) == 0 {
		t.Error("the change that reads carries no objects")
	}
	if c.Change == nil {
		t.Error("the change that reads carries no change")
	} else if n := len(c.Change.Meta.Record); n != 1 {
		t.Errorf("the change that reads carries %d record crossings, want 1", n)
	}

	var mu sync.Mutex
	var asked []string
	ws.Check(context.Background(), func(_ context.Context, dir string) (protocol.Report, error) {
		mu.Lock()
		defer mu.Unlock()
		asked = append(asked, filepath.Base(dir))
		return protocol.Report{}, nil
	}, 2, func(*Change) {})
	mu.Lock()
	defer mu.Unlock()
	if !slices.Contains(asked, "readable") {
		t.Errorf("the gate was not asked about the change that reads: %v", asked)
	}
	if slices.Contains(asked, "broken") {
		t.Errorf("the gate was asked about the change that will not read: %v", asked)
	}
}

// When every change folder of the project will not read, each is still listed
// and each carries its own non-empty reason.
func TestEveryChangeThatWillNotReadCarriesItsOwnReason(t *testing.T) {
	root := filepath.Join(t.TempDir(), "changes")
	for _, name := range []string{"one", "two", "three"} {
		makeChangeFolder(t, root, name, true)
	}
	ws, err := Open(nil, root)
	if err != nil {
		t.Fatalf("opening a project whose every change will not read failed: %v", err)
	}
	if len(ws.Changes) != 3 {
		t.Fatalf("%d changes, want 3", len(ws.Changes))
	}
	seen := map[string]string{}
	for _, c := range ws.Changes {
		if c.Unreadable == "" {
			t.Errorf("the change %q carries no reason", c.Name())
		}
		if other, ok := seen[c.Unreadable]; ok {
			t.Errorf("the changes %q and %q carry the same reason %q", other, c.Name(), c.Unreadable)
		}
		seen[c.Unreadable] = c.Name()
	}
}

// A folder holding no intent document is not a change and is not listed, as
// today.
func TestAFolderThatIsNotAChangeIsNotListed(t *testing.T) {
	root := filepath.Join(t.TempDir(), "changes")
	makeChangeFolder(t, root, "a-change", false)
	if err := os.MkdirAll(filepath.Join(root, "not-a-change"), 0o755); err != nil {
		t.Fatal(err)
	}
	ws, err := Open(nil, root)
	if err != nil {
		t.Fatalf("opening a project of a change and a non-change failed: %v", err)
	}
	if len(ws.Changes) != 1 {
		t.Fatalf("%d changes, want 1", len(ws.Changes))
	}
	if got := ws.Changes[0].Name(); got != "a-change" {
		t.Errorf("the change is %q, want a-change", got)
	}
	if namedChange(ws, "not-a-change") != nil {
		t.Error("a folder holding no intent document is listed as a change")
	}
}
