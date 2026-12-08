package language

import (
	"slices"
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
