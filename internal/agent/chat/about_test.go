package chat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/igannytskyi/iflow/internal/tuning"
)

// The record of versions of the specification written over since is told
// apart from that of the one that stands.
func TestWhatIsHandedTellsTheRecordOfNowFromThatOfBefore(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	record := `{"n":1,"at":"2026-12-07","stage":"specification","object":"S","note":"class C2; 3 criteria"}` + "\n" +
		`{"n":2,"at":"2026-12-07","stage":"specification","object":"S","note":"sent back: a test cannot pass"}` + "\n" +
		`{"n":3,"at":"2026-12-16","stage":"specification","object":"S","note":"written again before admission, after the gate refused it"}` + "\n" +
		`{"n":4,"at":"2026-12-16","stage":"review","object":"S","note":"nothing stops it"}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "record.jsonl"), []byte(record), 0o644); err != nil {
		t.Fatal(err)
	}
	about := AboutTask(dir, tuning.Chat{})
	now, before, ok := strings.Cut(about, "Its record before that")
	if !ok || !strings.Contains(now, "nothing stops it") || strings.Contains(now, "a test cannot pass") || !strings.Contains(before, "a test cannot pass") {
		t.Errorf("handed:\n%s", about)
	}
}
