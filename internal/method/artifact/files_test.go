package artifact

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// A change read from a copy of another machine's files is the change it is
// there: its paths are where it is carried, and what it holds is what the
// files hold.
func TestAChangeReadFromACopyKeepsItsPathsWhereItIsCarried(t *testing.T) {
	src, err := filepath.Abs(filepath.Join("..", "..", "..", "examples", "greeting", "changes"))
	if err != nil {
		t.Fatal(err)
	}
	copied := filepath.Join(t.TempDir(), "changes")
	if err := os.CopyFS(copied, os.DirFS(src)); err != nil {
		t.Fatal(err)
	}
	files := Copy{From: "/srv/projects/greeting/changes", To: copied}

	here := Folders(src)
	there := FoldersIn(files, files.From)
	if len(here) == 0 || len(there) != len(here) {
		t.Fatalf("the copy holds %d changes, the disk %d", len(there), len(here))
	}
	for i := range here {
		want, err := Load(here[i])
		if err != nil {
			t.Fatal(err)
		}
		got, err := LoadFrom(files, there[i])
		if err != nil {
			t.Fatal(err)
		}
		if got.Dir != filepath.Join(files.From, filepath.Base(here[i])) || got.Root != "/srv/projects/greeting" {
			t.Errorf("the change is at %s in %s, not where it is carried", got.Dir, got.Root)
		}
		if !reflect.DeepEqual(got.Meta, want.Meta) || got.SpecDigest != want.SpecDigest {
			t.Errorf("%s read from the copy is not what it is on the disk", got.Name())
		}
	}
	if _, err := files.ReadFile("/elsewhere/changes/x/intent.md"); err == nil {
		t.Error("a path outside the copy was read")
	}
}
