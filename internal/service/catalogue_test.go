package service

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A project's changes are newest first by what their records say, whatever
// the times of their files: in a clone they are all as old as the clone.
func TestAProjectsChangesAreNewestFirstByTheirRecords(t *testing.T) {
	t.Parallel()
	project, at := t.TempDir(), time.Now()
	for name, day := range map[string]string{"a": "2026-11-15", "b": "2026-11-14", "c": "2026-11-16"} {
		dir := filepath.Join(project, "changes", name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "record.jsonl"), []byte(`{"n":1,"at":"`+day+`","stage":"intent","object":"INT-1","note":"x"}`+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "00-intent.md"), []byte("# Intent\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(dir, at, at); err != nil {
			t.Fatal(err)
		}
	}
	got := ""
	for _, c := range Catalogue([]string{project})[0].Changes {
		got += filepath.Base(c.Dir)
	}
	if got != "cab" {
		t.Errorf("in the order %q, not cab", got)
	}
}
