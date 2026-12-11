package rex

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/igannytskyi/iflow/internal/worktree"
)

// Changes is the pane of the git of the intent in dir: lazygit in its
// worktree, which looks at it again every refresh, so that what the
// intent's agents write is seen file by file as they write it. Until the
// worktree is made — when the execution begins — and once it is removed —
// when the intent landed — the pane says so and looks again every so
// often; lazygit quit is begun again.
func Changes(ctx context.Context, dir, lazygit string, every, refresh time.Duration, in, out *os.File) error {
	if lazygit == "" {
		fmt.Fprintln(out, paint(yellow, "lazygit is not found: the intent's changes show here once it is on the PATH"))
		<-ctx.Done()
		return nil
	}
	root, err := worktree.Root()
	if err != nil {
		return err
	}
	config, err := lazygitConfig(refresh)
	if err != nil {
		return err
	}
	t := worktree.Of(root, projectOf(dir), filepath.Base(dir))
	told := false
	for {
		if t.Exists() {
			told = false
			cmd := exec.CommandContext(ctx, lazygit, "--use-config-file", config)
			cmd.Dir, cmd.Stdin, cmd.Stdout, cmd.Stderr = t.Dir, in, out, out
			_ = cmd.Run()
		} else if !told {
			fmt.Fprint(out, "\x1b[H\x1b[2J"+paint(dim, "the intent's worktree is made when its execution begins: what its agents write shows here, file by file, as they write it\n"))
			told = true
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(every):
		}
	}
}

// lazygitConfig is the file lazygit is begun with in the changes pane: it
// looks at the worktree again every refresh, fetches nothing — a worktree
// of an intent has nothing to fetch — and greets with nothing.
func lazygitConfig(refresh time.Duration) (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	file := filepath.Join(cache, "iflow", "lazygit-changes.yml")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return "", err
	}
	seconds := max(1, int(refresh/time.Second))
	return file, writeIfChanged(file, fmt.Sprintf("refresher:\n  refreshInterval: %d\n  fetchInterval: 0\ndisableStartupPopups: true\ngui:\n  showRandomTip: false\n", seconds))
}

// writeIfChanged writes text to file where it does not hold it already.
func writeIfChanged(file, text string) error {
	if b, err := os.ReadFile(file); err == nil && string(b) == text {
		return nil
	}
	return os.WriteFile(file, []byte(text), 0o644)
}
