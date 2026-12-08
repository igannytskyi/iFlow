package architecture

import (
	"bufio"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/igannytskyi/iflow/internal/language"
	"github.com/igannytskyi/iflow/internal/method/gate"
	"github.com/igannytskyi/iflow/internal/tooling"
)

// TestMain runs every test here from the module's root, where the tree it
// reads lies: this directory holds the tests and nothing they read.
func TestMain(m *testing.M) {
	if err := os.Chdir(filepath.Join("..", "..")); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

// The order packages may import one another in is the table in
// docs/code.md, read here, so that what is written and what is checked are
// one thing.

// engine is what carries or judges the work, which a screen never imports.
var engine = []string{"flow", "agent/harness", "agent/chat", "method/gate", "estate"}

// screens are the packages a person looks at.
var screens = []string{"screen/ui", "screen/tui"}

const module = gate.Module

// levels reads the table of levels from docs/code.md: each package's level.
func levels(t *testing.T) map[string]int {
	t.Helper()
	f, err := os.Open("docs/code.md")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	row := regexp.MustCompile(`^\| (\d+) [^|]*\| ([^|]*)\|`)
	name := regexp.MustCompile("`([^`]+)`")
	level := map[string]int{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		m := row.FindStringSubmatch(sc.Text())
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[1])
		for _, p := range name.FindAllStringSubmatch(m[2], -1) {
			level[p[1]] = n
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if len(level) == 0 {
		t.Fatal("docs/code.md has no table of levels")
	}
	return level
}

// imports is every package of the module, by its short name, with the
// packages of the module it imports.
func imports(t *testing.T) map[string][]string {
	t.Helper()
	out, err := exec.Command("go", "list", "-f", `{{.ImportPath}}{{range .Imports}} {{.}}{{end}}`, "./...").Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	pkgs := map[string][]string{}
	for line := range strings.Lines(string(out)) {
		fields := strings.Fields(line)
		var own []string
		for _, imp := range fields[1:] {
			if short, ok := shortName(imp); ok {
				own = append(own, short)
			}
		}
		short, _ := shortName(fields[0])
		pkgs[short] = own
	}
	return pkgs
}

// shortName is a package's path as docs/code.md writes it: within
// internal/ without it, the module's root as iflow; ok is false for a
// package outside the module.
func shortName(path string) (string, bool) {
	switch {
	case path == module:
		return "iflow", true
	case strings.HasPrefix(path, module+"/internal/"):
		return strings.TrimPrefix(path, module+"/internal/"), true
	case strings.HasPrefix(path, module+"/"):
		return strings.TrimPrefix(path, module+"/"), true
	}
	return "", false
}

// placed is the level of pkg: its own, or that of the package whose
// internal/ holds it.
func placed(level map[string]int, pkg string) (int, bool) {
	if n, ok := level[pkg]; ok {
		return n, true
	}
	if owner, _, ok := strings.Cut(pkg, "/internal/"); ok {
		n, ok := level[owner]
		return n, ok
	}
	return 0, false
}

func TestEveryPackageHasItsLevel(t *testing.T) {
	t.Parallel()
	level, pkgs := levels(t), imports(t)
	for pkg := range pkgs {
		if _, ok := placed(level, pkg); !ok {
			t.Errorf("%s has no level in docs/code.md", pkg)
		}
	}
	for pkg := range level {
		if _, ok := pkgs[pkg]; !ok {
			t.Errorf("docs/code.md places %s, which is no package", pkg)
		}
	}
}

func TestPackagesImportDownward(t *testing.T) {
	t.Parallel()
	level, pkgs := levels(t), imports(t)
	for pkg, imps := range pkgs {
		own, ok := placed(level, pkg)
		if !ok {
			continue // said by TestEveryPackageHasItsLevel
		}
		for _, imp := range imps {
			if strings.HasPrefix(imp, pkg+"/internal/") {
				continue // a package's own internals
			}
			if n, ok := placed(level, imp); ok && n >= own {
				t.Errorf("%s (level %d) imports %s (level %d): imports run downward only", pkg, own, imp, n)
			}
		}
	}
}

func TestScreensDoNotReachTheEngine(t *testing.T) {
	t.Parallel()
	pkgs := imports(t)
	for _, screen := range screens {
		var got []string
		for _, imp := range pkgs[screen] {
			if slices.Contains(engine, imp) {
				got = append(got, imp)
			}
		}
		if len(got) > 0 {
			t.Errorf("%s imports the engine %v: a screen asks the service", screen, got)
		}
	}
}

func TestOnlyScreensImportScreens(t *testing.T) {
	t.Parallel()
	for pkg, imps := range imports(t) {
		if strings.HasPrefix(pkg, "screen/") || strings.HasPrefix(pkg, "cmd/") {
			continue
		}
		for _, imp := range imps {
			if strings.HasPrefix(imp, "screen/") {
				t.Errorf("%s imports %s: the service and what it carries know no screen", pkg, imp)
			}
		}
	}
}

// core reads the packages of the core from docs/code.md.
func core(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile("docs/code.md")
	if err != nil {
		t.Fatal(err)
	}
	_, line, ok := strings.Cut(string(b), "- The core is ")
	if !ok {
		t.Fatal("docs/code.md does not say which packages are the core")
	}
	line, _, _ = strings.Cut(line, ":")
	var pkgs []string
	for _, m := range regexp.MustCompile("`([^`]+)`").FindAllStringSubmatch(line, -1) {
		pkgs = append(pkgs, m[1])
	}
	return pkgs
}

// specifics is what a language or a tool is known by: each a pattern a
// string of the core must not match.
func specifics() []*regexp.Regexp {
	word := func(w string) *regexp.Regexp {
		return regexp.MustCompile(`(^|[^\w.-])` + regexp.QuoteMeta(w) + `($|[^\w-])`)
	}
	var out []*regexp.Regexp
	for _, l := range language.Known() {
		out = append(out, word(l.Name))
		for _, m := range l.Marks {
			out = append(out, word(m))
		}
		for _, e := range l.Exts {
			out = append(out, regexp.MustCompile(`\w`+regexp.QuoteMeta(e)+`\b`))
		}
		for _, p := range l.Tools {
			if len(p) > 4 { // a shorter one is a word of English as well: go, node
				out = append(out, word(p))
			}
		}
	}
	for _, tl := range tooling.Known() {
		out = append(out, word(tl.Name))
		for _, c := range tl.Configs {
			out = append(out, word(c))
		}
	}
	return out
}

// The core names no language or tool: what is particular to one is a
// plug-in's, and the core reads it only through what the plug-in answers.
func TestTheCoreNamesNoLanguageOrTool(t *testing.T) {
	t.Parallel()
	bad := specifics()
	for _, pkg := range core(t) {
		files, _ := filepath.Glob(filepath.Join("internal", filepath.FromSlash(pkg), "*.go"))
		for _, file := range files {
			if strings.HasSuffix(file, "_test.go") {
				continue
			}
			f, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(f, func(n ast.Node) bool {
				lit, ok := n.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				s, _ := strconv.Unquote(lit.Value)
				for _, re := range bad {
					if m := re.FindString(s); m != "" {
						t.Errorf("%s names %q, which is a language's or a tool's: %.80q", file, strings.TrimSpace(m), s)
					}
				}
				return true
			})
		}
	}
}

// sources is every Go file of the program that is not a test's, nor data a
// test reads.
func sources(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, root := range []string{"internal", "cmd", "config"} {
		err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && d.Name() == "testdata" {
				return filepath.SkipDir
			}
			if !d.IsDir() && strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go") {
				out = append(out, p)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// units are the time package's units of a duration.
var units = []string{"Nanosecond", "Microsecond", "Millisecond", "Second", "Minute", "Hour"}

// No amount of time is written into code: a wait, a bound, a pace is
// configuration (config/tuning.json, config/timing.json). A unit stands in
// code only as a unit — what a duration is rounded or divided to, or a
// count read from elsewhere is multiplied by.
func TestNoAmountOfTimeIsWrittenInCode(t *testing.T) {
	t.Parallel()
	for _, file := range sources(t) {
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		var stack []ast.Node
		ast.Inspect(f, func(n ast.Node) bool {
			if n == nil {
				stack = stack[:len(stack)-1]
				return true
			}
			if sel, ok := n.(*ast.SelectorExpr); ok && isTimeUnit(sel) && !asUnit(sel, stack) {
				t.Errorf("%s writes an amount of time (time.%s): it is configuration", file, sel.Sel.Name)
			}
			stack = append(stack, n)
			return true
		})
	}
}

// isTimeUnit says whether sel is one of the time package's units.
func isTimeUnit(sel *ast.SelectorExpr) bool {
	x, ok := sel.X.(*ast.Ident)
	return ok && x.Name == "time" && slices.Contains(units, sel.Sel.Name)
}

// asUnit says whether a unit, under the nodes of stack, stands as a unit:
// the argument of Round or Truncate, or what a duration is divided by.
func asUnit(sel *ast.SelectorExpr, stack []ast.Node) bool {
	if len(stack) == 0 {
		return false
	}
	switch p := stack[len(stack)-1].(type) {
	case *ast.CallExpr:
		if f, ok := p.Fun.(*ast.SelectorExpr); ok && (f.Sel.Name == "Round" || f.Sel.Name == "Truncate") {
			return true
		}
	case *ast.BinaryExpr:
		// Divided by, or multiplying a count read from elsewhere — no
		// number written beside it — it converts; never an amount.
		other := p.X
		if p.X == ast.Expr(sel) {
			other = p.Y
		}
		return p.Op == token.QUO && p.Y == ast.Expr(sel) || p.Op == token.MUL && !holdsNumber(other)
	}
	return false
}

// holdsNumber says whether a number is written anywhere in e.
func holdsNumber(e ast.Expr) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		if l, ok := n.(*ast.BasicLit); ok && (l.Kind == token.INT || l.Kind == token.FLOAT) {
			found = true
		}
		return !found
	})
	return found
}

// A comment states its rule, not the incident it came of: a date in one
// is a story that belongs in the history and the backlog.
func TestNoCommentTellsAnIncidentByItsDate(t *testing.T) {
	t.Parallel()
	date := regexp.MustCompile(`\b(20\d\d-)?(0[1-9]|1[0-2])-(0[1-9]|[12]\d|3[01])\b`)
	for _, file := range sources(t) {
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, g := range f.Comments {
			if m := date.FindString(g.Text()); m != "" {
				t.Errorf("%s: a comment tells of %s; state the rule it showed instead", file, m)
			}
		}
	}
}

// Every test of a package is in the file named after the file it tests, so
// that a test has one place; a test of the whole is under test/, and the
// module's root holds none.
func TestEveryTestFileNamesTheFileItTests(t *testing.T) {
	for _, root := range []string{"internal", "cmd", "config"} {
		err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && d.Name() == "testdata" {
				return filepath.SkipDir
			}
			if d.IsDir() || !strings.HasSuffix(p, "_test.go") {
				return nil
			}
			if _, err := os.Stat(strings.TrimSuffix(p, "_test.go") + ".go"); err != nil {
				t.Errorf("%s names no file of its package: its tests belong in the test file of the file that holds what they test", p)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	root, _ := filepath.Glob("*_test.go")
	for _, p := range root {
		t.Errorf("%s is a test at the module's root: a test of the whole lives under test/", p)
	}
}
