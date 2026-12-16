package flow

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/igannytskyi/iflow/internal/agent/harness"
)

// What an agent wrote before its run was cut from outside — the model's
// server turned it away, the person stopped it, the service ended — is
// work, though no candidate. It is kept apart from the candidates, which a
// resumed run makes anew; and the unit, carried again as it was asked and
// on the ground it was written on, goes on from it. Asked otherwise, or on
// other ground, it begins anew.

const (
	leftDir  = "left"     // in the change's folder, one folder a candidate
	leftMark = "LEFT_OFF" // what they were written for, and on
)

// leftAsk is what the agent going on from it is told.
const leftAsk = "\n\n## Where it was left off\n\nAn agent before you was cut off while it worked on this unit, by no fault of the work; what it wrote is in the workspace. Read it, run the tests, and go on from there: do not write again what stands."

// leftOn marks what a unit was asked, and how the files changed stood
// before it: the same mark is the same work.
func leftOn(goal string, before map[string][32]byte, changes []harness.Change) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00", goal)
	for _, c := range changes {
		was, there := before[c.Path]
		fmt.Fprintf(h, "%s\x00%v\x00%x\x00", c.Path, there, was)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// leaveOff keeps in dir what the agent left in ws of what it may change,
// in place of what was left before.
func leaveOff(dir, ws, goal string, scope []string, before map[string][32]byte) error {
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	changes, err := harness.Since(ws, before)
	if err != nil {
		return err
	}
	changes = slices.DeleteFunc(changes, func(c harness.Change) bool { return c.Path != LedgerFile && !inScope(c.Path, scope) })
	if len(changes) == 0 {
		return nil
	}
	if err := harness.Keep(ws, changes, filepath.Join(dir, "files")); err != nil {
		return err
	}
	var paths strings.Builder
	for _, c := range changes {
		paths.WriteString(c.Path + "\n")
	}
	return os.WriteFile(filepath.Join(dir, leftMark), []byte(leftOn(goal, before, changes)+"\n"+paths.String()), 0o644)
}

// goOn lays in ws what was left in dir of this very work, and says whether
// any was.
func goOn(dir, ws, goal string, before map[string][32]byte) (bool, error) {
	b, err := os.ReadFile(filepath.Join(dir, leftMark))
	if err != nil {
		return false, nil // nothing was left
	}
	mark, rest, _ := strings.Cut(string(b), "\n")
	var changes []harness.Change
	for p := range strings.Lines(rest) {
		changes = append(changes, harness.Change{Path: strings.TrimSuffix(p, "\n")})
	}
	if leftOn(goal, before, changes) != mark {
		return false, nil
	}
	if _, err := harness.Overlay(filepath.Join(dir, "files"), ws); err != nil {
		return false, err
	}
	return true, nil
}
