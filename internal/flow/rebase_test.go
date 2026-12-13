package flow

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/igannytskyi/iflow/internal/estate"
	"github.com/igannytskyi/iflow/internal/method/gate"
)

// Edits apart from each other merge; edits of the same lines do not.
func TestEditsApartMergeAndEditsOfOneLineDoNot(t *testing.T) {
	t.Parallel()
	base := "package greet\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n"
	ours := "package greet\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n\nfunc Shout(n string) string { return Greet(n) + \"!\" }\n"
	theirs := "// Package greet greets.\npackage greet\n\nfunc Greet(n string) string { return \"Hello, \" + n }\n"
	m, clean, err := merge3([]byte(base), []byte(ours), []byte(theirs))
	if err != nil || !clean {
		t.Fatalf("edits apart did not merge: %v %v\n%s", clean, err, m)
	}
	if s := string(m); !strings.Contains(s, "// Package greet greets.") || !strings.Contains(s, "func Shout") {
		t.Errorf("the merge lost an edit:\n%s", s)
	}
	clash := "package greet\n\nfunc Greet(n string) string { return \"Hi, \" + n }\n"
	shout := "package greet\n\nfunc Greet(n string) string { return \"HELLO, \" + n }\n"
	if _, clean, err := merge3([]byte(base), []byte(shout), []byte(clash)); err != nil || clean {
		t.Errorf("edits of the same line merged: %v %v", clean, err)
	}
}

// The merged ground is judged as the estate is: in a repository of its
// history, so a test that reads version control passes there as it does in
// the estate; and where the suite fails, the test that failed is named, not
// the packages that passed after it.
func TestAMergedGroundThatFailsNamesTheTestThatFailed(t *testing.T) {
	t.Parallel()
	repo := estateFixture(t)
	reads := "package greet\n\nimport (\n\t\"os/exec\"\n\t\"testing\"\n)\n\nfunc TestHistoryIsThere(t *testing.T) {\n\tif err := exec.Command(\"git\", \"cat-file\", \"-e\", \"HEAD\").Run(); err != nil {\n\t\tt.Fatal(err)\n\t}\n}\n\nfunc TestGreets(t *testing.T) {\n\tif Greet(\"a\") != \"Hello, a\" {\n\t\tt.Fatal(Greet(\"a\"))\n\t}\n}\n"
	if err := os.WriteFile(filepath.Join(repo, "reads_test.go"), []byte(reads), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-qm", "one"}} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	est := estate.NewLocal()
	r := New(Config{Estate: est, Gate: gate.New(est), Person: "a test"}, repo, "greet", func() {})
	prof, ok := detect(repo)
	if !ok {
		t.Fatal("the estate's runner is not known")
	}
	if failed := r.holds(context.Background(), prof, nil); failed != "" {
		t.Errorf("the estate as it stands fails on the merged ground: %s", failed)
	}
	broken := map[string][]byte{"greet.go": []byte("package greet\n\nfunc Greet(n string) string { return \"Hi, \" + n }\n")}
	if failed := r.holds(context.Background(), prof, broken); !strings.Contains(failed, "TestGreets") || strings.Contains(failed, "TestHistoryIsThere") {
		t.Errorf("the failing test is not named alone: %q", failed)
	}
	if !strings.Contains(r.checked, "TestGreets") {
		t.Errorf("what the suite said is not kept for the stop:\n%s", r.checked)
	}
}
