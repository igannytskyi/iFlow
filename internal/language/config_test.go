package language

import (
	"slices"
	"strings"
	"testing"
)

// Each language's commands, built from config/languages.json, are the
// commands its runner is asked: names joined or repeated, files of the
// language only, places filled.
func TestTheConfiguredCommandsAreTheRunnersOwn(t *testing.T) {
	t.Parallel()
	of := func(name string) Language {
		t.Helper()
		for _, l := range known {
			if l.Name == name {
				return l
			}
		}
		t.Fatalf("%s is not known", name)
		return Language{}
	}
	goL, py, node := of("go test"), of("pytest"), of("node --test")
	for _, c := range []struct {
		what      string
		got, want []string
	}{
		{"go only", goL.Only([]string{"TestA", "TestB"}), []string{"go", "test", "-count=1", "-run", "^(TestA|TestB)$", "./..."}},
		{"go focus", goL.Focus("TestA", "internal/x/"), []string{"go", "test", "-count=1", "-v", "-run", "TestA", "./internal/x/..."}},
		{"go format", goL.Format([]string{"a.go", "README.md", "b_test.go"}), []string{"gofmt", "-w", "a.go", "b_test.go"}},
		{"go format, none of it", goL.Format([]string{"README.md"}), nil},
		{"pytest only", py.Only([]string{"test_a", "test_b"}), []string{"python3", "-m", "pytest", "-q", "-k", "test_a or test_b"}},
		{"pytest report", py.Report.Cmd([]string{"test_a"}, "r.xml", "."), []string{"python3", "-m", "pytest", "-q", "-p", "no:cacheprovider", "-k", "test_a", "--junitxml=r.xml"}},
		{"pytest check", py.Check([]string{"a.py", "b.go"}), []string{"python3", "-m", "py_compile", "a.py"}},
		{"node only", node.Only([]string{"greets (a)", "b"}), []string{"node", "--test", `--test-name-pattern=greets \(a\)`, "--test-name-pattern=b"}},
		{"node check", node.Check([]string{"a.js"}), []string{"node", "--check", "a.js"}},
		{"node check of a compiled one", node.Check([]string{"a.ts"}), nil},
	} {
		if !slices.Equal(c.got, c.want) {
			t.Errorf("%s = %q, want %q", c.what, c.got, c.want)
		}
	}
	if goL.Report.Read == nil || goL.Report.Text == nil || goL.Report.Again == nil || goL.Tests == nil || goL.Packages == nil {
		t.Error("Go's code was not joined to its configuration")
	}
}

// A configuration that names what nothing can be is refused, saying what.
func TestAConfigurationThatCannotBeIsRefused(t *testing.T) {
	t.Parallel()
	base := entry{Name: "x test", Marks: []string{"x.mod"}, Exts: []string{".x"}}
	for what, c := range map[string]struct {
		e    entry
		said string
	}{
		"unnamed":          {entry{}, "is named"},
		"an unknown place": {func() entry { e := base; e.Only = command{"x", "{nam}"}; return e }(), "{nam}"},
		"a bad pattern":    {func() entry { e := base; e.NoneRan = "("; return e }(), "missing closing"},
	} {
		if _, err := build([]entry{c.e}); err == nil || !strings.Contains(err.Error(), c.said) {
			t.Errorf("%s: %v, want it to say %q", what, err, c.said)
		}
	}
}
