package console

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// A command run in a console is said in its who's file: what it is, what
// it said, how it ended; a step of who's own is a line of it.
func TestACommandIsSaidInItsWhosFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ctx := As(With(context.Background(), At(func() string { return dir })), "WU-001-02")
	out, done := Command(ctx, "/ws", []string{"go", "test", "./..."})
	_, _ = io.WriteString(out, "ok  \tgreet\t0.1s\n")
	done(true, 1500*time.Millisecond)
	Say(ctx, "› run go test ./...")
	b, err := os.ReadFile(filepath.Join(dir, "WU-001-02"+Ext))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"$ go test ./...", "in /ws", "ok  \tgreet", "— passed in 1.5s", "› run go test ./..."} {
		if !strings.Contains(string(b), want) {
			t.Errorf("the file does not say %q:\n%s", want, b)
		}
	}
	if got := Whos(dir); !slices.Equal(got, []string{"WU-001-02"}) {
		t.Errorf("the console holds %v", got)
	}
}

// What a command writes for a program is not shown to a person; that it
// ran, and how it ended, is.
func TestWhatIsWrittenForAProgramIsLeftOut(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ctx := As(With(context.Background(), At(func() string { return dir })), "WU-001-01")
	out, done := Command(Quiet(ctx), "/ws", []string{"runner", "--report"})
	_, _ = io.WriteString(out, `{"Action":"output"}`)
	done(false, time.Second)
	Say(ctx, "1 test failed")
	b, _ := os.ReadFile(filepath.Join(dir, "WU-001-01"+Ext))
	if s := string(b); strings.Contains(s, "Action") || !strings.Contains(s, "$ runner --report") || !strings.Contains(s, "— failed in 1s\n1 test failed") {
		t.Errorf("the file says:\n%s", b)
	}
}

// Without a console, or before its folder is known, a command says nothing
// anywhere and runs the same.
func TestWithoutAConsoleNothingIsSaid(t *testing.T) {
	t.Parallel()
	for _, ctx := range []context.Context{
		context.Background(),
		With(context.Background(), At(func() string { return "" })),
	} {
		out, done := Command(ctx, "/ws", []string{"true"})
		if out != io.Discard {
			t.Errorf("a command without a console is said somewhere: %v", out)
		}
		done(true, 0)
		Say(ctx, "nothing")
	}
}

// A who is a file's name whatever it holds: what cannot be in a name is a
// dash, and nothing leaves the console's folder.
func TestAWhoIsAFilesNameWhateverItHolds(t *testing.T) {
	t.Parallel()
	if got := Name("unit ../../x:y"); got != "unit ..-..-x-y"+Ext {
		t.Errorf("the name is %q", got)
	}
}
