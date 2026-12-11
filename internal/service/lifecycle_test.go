package service

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/igannytskyi/iflow/internal/flow"
	"github.com/igannytskyi/iflow/internal/service/protocol"
)

// A build is its code: the program and its copy signed apart for an app
// bundle are one build (11-29: the window opened from iFlow.app took itself
// for a later build than bin/iflow's service, replaced it, and the bench's
// run was lost); a program whose code differs is another.
func TestABuildIsItsCodeNotItsSignature(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("signing is macOS's")
	}
	if _, err := exec.LookPath("codesign"); err != nil {
		t.Skip("no codesign")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	code := func(path string) string {
		t.Helper()
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		id, err := codeID(f)
		if err != nil {
			t.Fatal(err)
		}
		return hex.EncodeToString(id)
	}
	copied := filepath.Join(t.TempDir(), "iflow")
	src, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(copied, src, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("codesign", "--force", "-s", "-", "--identifier", "org.iflow.test", copied).CombinedOutput(); err != nil {
		t.Skipf("codesign: %v %s", err, out)
	}
	if code(self) != code(copied) {
		t.Error("a copy signed apart is taken for another build")
	}
	if whole := func(p string) string {
		b, _ := os.ReadFile(p)
		h := sha256.Sum256(b)
		return hex.EncodeToString(h[:])
	}; whole(self) == whole(copied) {
		t.Fatal("the copy was not signed apart: the test proves nothing")
	}
	// Another program is other code, linked apart.
	if code(self) == code("/bin/ls") {
		t.Error("other code is taken for this build")
	}
}

// A screen speaks to the service it finds unless that service is older —
// and an older one carrying runs its replacement would lose, in this
// protocol, is spoken to all the same.
func TestAServiceCarryingTheBenchIsNotReplaced(t *testing.T) {
	id, at := Build()
	older := protocol.InitializeResult{Version: protocol.Version, Build: "0123456789ab", BuiltAt: at.Add(-time.Hour)}
	if id == "" || !Older(older) {
		t.Skip("this build cannot be told from another")
	}
	if speaksTo(older) {
		t.Error("an older service carrying nothing to lose is not replaced")
	}
	older.Unkept = 1
	if !speaksTo(older) {
		t.Error("an older service carrying the bench's runs is replaced")
	}
	older.Version--
	if speaksTo(older) {
		t.Error("a service of another protocol is spoken to")
	}
}

// The service says how many of its runs are at work, apart from those
// waiting on the person and those finished: what a restart would cut.
func TestTheServiceSaysWhichOfItsRunsAreAtWork(t *testing.T) {
	t.Parallel()
	s := &Service{}
	at := func(question string, finished bool) *entry {
		return &entry{run: &fakeRun{v: flow.View{Question: question}}, finished: finished}
	}
	s.runs = map[string]*entry{"a": at("", false), "b": at("Accept the specification?", false), "c": at("", true)}
	if got := s.identity(); got.Running != 2 || got.Working != 1 {
		t.Errorf("said %d run(s), %d at work; want 2, 1", got.Running, got.Working)
	}
}
