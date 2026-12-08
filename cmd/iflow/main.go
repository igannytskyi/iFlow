// Command iflow is the method as one program.
package main

import (
	"context"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/igannytskyi/iflow/internal/screen/cli"
	"github.com/igannytskyi/iflow/internal/tuning"
)

func main() {
	args := os.Args[1:]
	if len(args) == 0 && inAppBundle() {
		// Opened as an app — a double click, the Dock — the program is the
		// window: an app is started with nothing to say what to run.
		args = []string{"desk"}
		usePersonsPath()
	}
	if len(args) > 0 && args[0] == "desk" {
		// A window needs the main thread on some platforms, so the program
		// runs beside it and ends the process when it is done.
		go func() { os.Exit(run(args)) }()
		windowMain()
	}
	os.Exit(run(args))
}

func run(args []string) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	app, closeApp := cli.New(os.Stdout, os.Stderr)
	defer closeApp()
	return app.Run(ctx, args)
}

// inAppBundle says whether the program runs from inside a macOS app bundle,
// as its executable: <name>.app/Contents/MacOS/<program>.
func inAppBundle() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	dir := filepath.Dir(exe)
	return filepath.Base(dir) == "MacOS" && filepath.Base(filepath.Dir(dir)) == "Contents" &&
		strings.HasSuffix(filepath.Dir(filepath.Dir(dir)), ".app")
}

// usePersonsPath gives the program the PATH the person's shell gives what
// they run in a terminal. An app is started by the system with a bare one,
// without the tools — go, git, a test runner — the work is checked with.
func usePersonsPath() {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/zsh"
	}
	ctx, cancel := context.WithTimeout(context.Background(), tuning.Timings().Login.D())
	defer cancel()
	out, err := exec.CommandContext(ctx, shell, "-l", "-c", `printf %s "$PATH"`).Output()
	if path := strings.TrimSpace(string(out)); err == nil && path != "" {
		os.Setenv("PATH", path)
	}
}
