package gate

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// writeAged writes body at p as written ago, long enough for its metadata
// to be trusted.
func writeAged(t *testing.T, p, body string, ago time.Duration) {
	t.Helper()
	if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	when := time.Now().Add(-ago)
	if err := os.Chtimes(p, when, when); err != nil {
		t.Fatal(err)
	}
}

// A note that a command repeated names what it runs: the same file gives the
// same key, remembered or not, and the file changed gives another.
func TestARepeatKeyFollowsWhatTheCommandRuns(t *testing.T) {
	t.Parallel()
	cmd := []string{filepath.Join(t.TempDir(), "test.sh"), "-run", "X"}
	writeAged(t, cmd[0], "echo one\n", time.Hour)
	first, again := RepeatKey(cmd), RepeatKey(cmd)
	if first != again {
		t.Errorf("RepeatKey(%q) = %q, then %q of the same file", cmd, first, again)
	}
	writeAged(t, cmd[0], "echo two\n", time.Minute)
	if moved := RepeatKey(cmd); moved == first {
		t.Errorf("RepeatKey(%q) = %q after the file changed, as before it", cmd, moved)
	}
}
