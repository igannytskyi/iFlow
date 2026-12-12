package rex

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/service"
	"github.com/igannytskyi/iflow/internal/worktree"
)

// Changes is the pane of the git of the intent in dir: lazygit in its
// worktree, which looks at it again every refresh, so that what the
// intent's agents write is seen file by file as they write it. An intent
// without a worktree — carried before intents had one, or in an estate
// git does not keep — has its change shown as the change folder keeps it,
// a diff a file at a time, in less, drawn again when it changes. Until
// anything is written the pane says so and looks again every so often;
// lazygit or less quit is begun again.
func Changes(ctx context.Context, dir, lazygit, less string, every, refresh time.Duration, in, out *os.File) error {
	root, err := worktree.Root()
	if err != nil {
		return err
	}
	config, err := lazygitConfig(refresh)
	if err != nil {
		return err
	}
	t := worktree.Of(root, projectOf(dir), filepath.Base(dir))
	told, said := false, ""
	for {
		if t.Exists() && lazygit == "" {
			if !told {
				fmt.Fprint(out, "\x1b[H\x1b[2J"+paint(yellow, "lazygit is not found: the intent's changes show here once it is on the PATH\n"))
				told = true
			}
		} else if t.Exists() {
			told = false
			cmd := exec.CommandContext(ctx, lazygit, "--use-config-file", config)
			cmd.Dir, cmd.Stdin, cmd.Stdout, cmd.Stderr = t.Dir, in, out, out
			_ = cmd.Run()
		} else if d := kept(dir); d != "" {
			told = false
			if err := page(ctx, d, less, every, func() bool { return t.Exists() || kept(dir) != d }, in, out); err != nil {
				return err
			}
		} else if why := empty(dir); !told || why != said {
			fmt.Fprint(out, "\x1b[H\x1b[2J"+paint(dim, why+"\n"))
			told, said = true, why
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(every):
		}
	}
}

// empty is why the intent in dir shows no change: where it stands, as
// its folder says.
func empty(dir string) string {
	if _, err := os.Stat(filepath.Join(dir, string(artifact.Landing)+".json")); err == nil {
		return "it landed: its change is in the project, and its worktree is gone"
	}
	if rec, err := artifact.ReadRecord(dir); err == nil && len(rec) > 0 {
		switch rec[len(rec)-1].Stage {
		case "stopped", "closed":
			return "it stopped, and nothing it wrote is kept: carried again, it writes in a worktree of its own, and what it writes shows here"
		}
	}
	if _, err := os.Stat(filepath.Join(dir, string(artifact.Execution)+".json")); err != nil {
		return "no code is written yet: the requirements and the plan come first; once its execution begins, what its agents write shows here, file by file, as they write it"
	}
	return "nothing is written yet: what the intent's agents write shows here, file by file, as they write it"
}

// kept is the change of the intent in dir as its folder keeps it, a diff
// a file at a time, each begun with its path and what it adds and
// removes; "" where nothing is kept.
func kept(dir string) string {
	diffs, err := service.ChangeDiff(dir)
	if err != nil || len(diffs) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(paint(dim, "the change as its folder keeps it: this intent has no worktree") + "\n")
	for _, d := range diffs {
		fmt.Fprintf(&b, "\n%s %s %s\n", paint(bold, d.Path), paint(green, fmt.Sprintf("+%d", d.Added)), paint(red, fmt.Sprintf("−%d", d.Removed)))
		for _, l := range strings.Split(strings.TrimSuffix(d.Unified, "\n"), "\n") {
			switch {
			case strings.HasPrefix(l, "@@"):
				l = paint(cyan, l)
			case strings.HasPrefix(l, "+"):
				l = paint(green, l)
			case strings.HasPrefix(l, "-"):
				l = paint(red, l)
			}
			b.WriteString(l + "\n")
		}
	}
	return b.String()
}

// page shows text in less until it is quit or moved says, looked at every
// so often, that what it shows moved; without less, written once and held
// until then.
func page(ctx context.Context, text, less string, every time.Duration, moved func() bool, in, out *os.File) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(every):
				if moved() {
					cancel()
					return
				}
			}
		}
	}()
	if less == "" {
		fmt.Fprint(out, "\x1b[H\x1b[2J"+text)
		<-ctx.Done()
		return nil
	}
	f, err := os.CreateTemp("", "iflow-changes-*.diff")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.WriteString(text); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, less, "-R", "--", f.Name())
	cmd.Stdin, cmd.Stdout, cmd.Stderr = in, out, out
	_ = cmd.Run()
	return nil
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
