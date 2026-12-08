package language

import (
	"slices"
	"strings"
	"testing"

	"github.com/igannytskyi/iflow/internal/estate/reader"
)

// Tests the estate's runner did not run have not passed: that they ran is
// read from what the runner said.
func TestTestsThatDidNotRunDidNotPass(t *testing.T) {
	t.Parallel()
	for out, none := range map[string]bool{
		"ok  \texample.com/greeting\t0.257s [no tests to run]\n": true,
		"Ran 0 tests in 0.000s\n\nOK\n":                          true,
		"ℹ tests 0\nℹ pass 0\n":                                  true,
		"ok  \texample.com/greeting\t0.2s\n":                     false,
		"--- PASS: TestTitle (0.00s)\nok\n[no tests to run]\n":   false,
	} {
		if got := NothingRan(out, []string{"TestTitle"}); got != none {
			t.Errorf("NothingRan(%q) = %v, want %v", out, got, none)
		}
	}
}

// The tests a file declares are read as its language declares them.
func TestTestsAreReadInTheirLanguage(t *testing.T) {
	t.Parallel()
	for file, c := range map[string]struct {
		content string
		want    []string
	}{
		"a_test.go":  {"func TestA(t *testing.T) {}\nfunc helper() {}\nfunc TestB(t *testing.T) {}\n", []string{"TestA", "TestB"}},
		"test_a.py":  {"class T(unittest.TestCase):\n    def test_a(self):\n        pass\n    async def test_b(self):\n        pass\n    def helper(self): pass\n", []string{"test_a", "test_b"}},
		"a.test.js":  {"test(\"greet names the person\", () => {});\nit('says goodbye', () => {});\ndescribe(\"x\", () => {});\n", []string{"greet names the person", "says goodbye"}},
		"lib.rs":     {"#[test]\nfn adds() {}\n#[test]\n#[should_panic]\npub fn panics() {}\nfn helper() {}\n", []string{"adds", "panics"}},
		"ATest.java": {"@Test\nvoid greets() {}\n@Test public void bids() {}\n", []string{"greets", "bids"}},
		"README.md":  {"func TestNothing", nil},
	} {
		if got := TestsDeclared(file, []byte(c.content)); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", file, got, c.want)
		}
	}
}

// Every language the framework knows says, from its table alone, how its
// estates are recognised and how its runner reports each test — or, where
// it writes no report, how it says it ran none; and the tests of every file
// of it are read from its tree, Go's by go/ast. A Gradle build script
// declares no test.
func TestEachLanguageIsOneEntry(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	for _, l := range known {
		if l.Name == "" || len(l.Marks) == 0 || len(l.Exts) == 0 || (l.Report == nil && l.NoneRan == nil) {
			t.Errorf("%q leaves out what every language says: %+v", l.Name, l)
		}
		for _, e := range l.Exts {
			if _, ok := reader.Tests("a"+e, nil); !ok && e != ".go" && e != ".kts" {
				t.Errorf("the tests of a %s file are not read from its tree", e)
			}
		}
		for _, e := range l.Exts {
			if seen[e] {
				t.Errorf("%s is claimed by two languages", e)
			}
			seen[e] = true
		}
	}
	for file, want := range map[string]string{"a_test.go": "go test", "test_a.py": "pytest", "a.test.ts": "node --test", "lib.rs": "cargo test", "ATest.kt": "gradle test"} {
		if l, ok := OfFile(file); !ok || l.Name != want {
			t.Errorf("%s is read as %q, want %q", file, l.Name, want)
		}
	}
}

// Each language checks its own files in a moment, running nothing.
func TestAFileIsCheckedInItsLanguage(t *testing.T) {
	t.Parallel()
	if got := QuickCheck([]string{"a.py", "b.py"}); !slices.Equal(got, []string{"python3", "-m", "py_compile", "a.py", "b.py"}) {
		t.Errorf("python's check: %q", got)
	}
	if got := QuickCheck([]string{"a.js"}); !slices.Equal(got, []string{"node", "--check", "a.js"}) {
		t.Errorf("node's check: %q", got)
	}
}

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
