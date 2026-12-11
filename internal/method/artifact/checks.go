package artifact

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// ChecksFile is what the checks a run of the change stopped on said — the
// command run and what it wrote — kept beside the change when it stops on
// checks, and gone when it stops on anything else, so that it never speaks
// of a stop it was not the cause of.
const ChecksFile = "checks.txt"

// KeepChecks keeps what the checks said in the change in dir, or, said ""
// of them, removes what was kept of an earlier stop.
func KeepChecks(dir, said string) error {
	file := filepath.Join(dir, ChecksFile)
	if said == "" {
		if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	return os.WriteFile(file, []byte(said), 0o644)
}

// Checks is what the checks the change in dir last stopped on said, ""
// where it did not stop on checks.
func Checks(dir string) string {
	b, err := os.ReadFile(filepath.Join(dir, ChecksFile))
	if err != nil {
		return ""
	}
	return string(b)
}
