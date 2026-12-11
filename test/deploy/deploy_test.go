package deploy

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestMain runs every test here from the module's root, where the tree it
// reads lies: this directory holds the tests and nothing they read.
func TestMain(m *testing.M) {
	if err := os.Chdir(filepath.Join("..", "..")); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

// fakeIflow stands in for the program: it answers as the build baked into it,
// and keeps what it runs in the file the socket names, so that what a deploy
// leaves behind is read from the running thing, never from the task's text.
func fakeIflow(build string) string {
	return `#!/usr/bin/env bash
state="${IFLOW_SOCKET:?}.state"
case "${1:-} ${2:-}" in
"build ")
	echo '` + build + `'
	;;
"service restart"|"service start")
	printf '%s' '` + build + `' > "$state"
	echo "the service runs build '` + build + `'"
	;;
"service stop")
	rm -f "$state"
	echo "the service ended"
	;;
"service status")
	if [ -f "$state" ]; then
		echo "the service runs: build $(cat "$state")"
	else
		echo "no service runs"
	fi
	;;
esac
`
}

// sandboxCheckout lays a checkout whose server steps are answered in the
// sandbox's place, so the deploy task can be run to its end without a droplet.
// bin/iflow is the build this Mac ran before deploy; the build task puts
// new-iflow — this checkout's commit — in its place.
func sandboxCheckout(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()

	script, err := os.ReadFile("mise-tasks/deploy")
	if err != nil {
		t.Fatal(err)
	}
	sandboxWrite(t, filepath.Join(dir, "mise-tasks/deploy"), string(script), 0o755)

	sandboxWrite(t, filepath.Join(dir, "deploy/lib.sh"), `digitalocean() { :; }
server_ip() { echo 127.0.0.1; }
pushed() { echo deadbeef; }
build_there() { :; }
install_units() { :; }
wait_idle() { :; }
`, 0o644)

	sandboxWrite(t, filepath.Join(dir, "new-iflow"), fakeIflow("this-checkouts-build"), 0o755)
	sandboxWrite(t, filepath.Join(dir, "mise-tasks/build"), `#!/usr/bin/env bash
set -euo pipefail
cp "$(dirname "$0")/../new-iflow" bin/iflow
chmod +x bin/iflow
`, 0o755)
	sandboxWrite(t, filepath.Join(dir, "mise-tasks/install"), `#!/usr/bin/env bash
set -euo pipefail
bundle="${APP:?}"
mkdir -p "$bundle/Contents/MacOS"
cp bin/iflow "$bundle/Contents/MacOS/iflow"
chmod +x "$bundle/Contents/MacOS/iflow"
bin/iflow service restart
`, 0o755)

	sandboxWrite(t, filepath.Join(dir, "bin/iflow"), fakeIflow("an-older-build"), 0o755)
	return dir
}

// sandboxDeploy runs the checkout's deploy task as mise run deploy does, its
// server steps answered in the sandbox's place.
func sandboxDeploy(t *testing.T, dir, bundle string) string {
	t.Helper()
	cmd := exec.Command("bash", filepath.Join(dir, "mise-tasks/deploy"))
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"APP="+bundle,
		"IFLOW_SOCKET="+filepath.Join(dir, "sock"),
		"IFLOW_DOMAIN=example.com",
		"IFLOW_DROPLET=sandbox",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("mise run deploy: %v\n%s", err, out)
	}
	return string(out)
}

// sandboxRun runs a program in the sandbox — bin/iflow, or the copy in the app
// bundle — and returns what it says.
func sandboxRun(t *testing.T, dir, name string, args ...string) string {
	t.Helper()
	cmd := exec.Command(filepath.Join(dir, name), args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "IFLOW_SOCKET="+filepath.Join(dir, "sock"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func sandboxWrite(t *testing.T, path, text string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
}

func TestDeployLeavesThisMacsWindowAndServiceOnTheCheckoutCommit(t *testing.T) {
	dir := sandboxCheckout(t)
	bundle := filepath.Join(dir, "iFlow.app")
	sandboxWrite(t, filepath.Join(bundle, "Contents/MacOS/iflow"), fakeIflow("an-older-build"), 0o755)

	// This Mac runs an older build of this program when deploy starts.
	if got := sandboxRun(t, dir, "bin/iflow", "service", "start"); !strings.Contains(got, "an-older-build") {
		t.Fatalf("the older service did not start: %s", got)
	}

	sandboxDeploy(t, dir, bundle)

	want := sandboxRun(t, dir, "bin/iflow", "build")
	if got := sandboxRun(t, dir, "bin/iflow", "service", "status"); !strings.Contains(got, want) {
		t.Errorf("the service runs %q, want this checkout's build %q", got, want)
	}
	if got := sandboxRun(t, dir, "iFlow.app/Contents/MacOS/iflow", "build"); got != want {
		t.Errorf("the app bundle's copy is build %q, want this checkout's build %q", got, want)
	}
}

func TestDeployWithNoAppBundleRunsTheWindowFromBin(t *testing.T) {
	dir := sandboxCheckout(t)
	bundle := filepath.Join(dir, "no-iFlow.app")

	if got := sandboxRun(t, dir, "bin/iflow", "service", "start"); !strings.Contains(got, "an-older-build") {
		t.Fatalf("the older service did not start: %s", got)
	}

	out := sandboxDeploy(t, dir, bundle)

	want := sandboxRun(t, dir, "bin/iflow", "build")
	if got := sandboxRun(t, dir, "bin/iflow", "service", "status"); !strings.Contains(got, want) {
		t.Errorf("the service runs %q, want this checkout's build %q", got, want)
	}
	if _, err := os.Stat(bundle); !os.IsNotExist(err) {
		t.Errorf("deploy made an app bundle where none was: %v", err)
	}
	if !strings.Contains(out, "bin/iflow desk") {
		t.Errorf("deploy does not leave the window as bin/iflow desk:\n%s", out)
	}
}
