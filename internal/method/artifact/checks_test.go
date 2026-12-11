package artifact

import "testing"

func TestWhatTheChecksSaidIsKeptUntilAStopOnSomethingElse(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if got := Checks(dir); got != "" {
		t.Fatalf("a change never stopped holds what checks said: %q", got)
	}
	if err := KeepChecks(dir, "go test ./...\nFAIL x"); err != nil {
		t.Fatal(err)
	}
	if got := Checks(dir); got != "go test ./...\nFAIL x" {
		t.Fatalf("kept %q", got)
	}
	if err := KeepChecks(dir, ""); err != nil {
		t.Fatal(err)
	}
	if got := Checks(dir); got != "" {
		t.Fatalf("a stop on something else left %q", got)
	}
	if err := KeepChecks(dir, ""); err != nil {
		t.Fatalf("nothing kept to remove is no fault: %v", err)
	}
}
