package flow

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/igannytskyi/iflow/internal/estate/reader"
	"github.com/igannytskyi/iflow/internal/testrun"
)

// language is everything the framework knows of one language, in one
// place: how an estate written in it is recognised, how its tests are run
// — all, by name, under a folder — how its code is built and one file of
// it checked, its one form, how a test is declared in it, and how a run of
// its tests names the line of a test file it failed at. A field left empty
// is something the language does not have, or the framework does not yet
// know of it; nothing is guessed in its place.
type language struct {
	name string
	// marks are files at an estate's root whose presence says it is in
	// this language; exts are the extensions of its source files.
	marks, exts []string
	// suite runs every test; only, the tests named; focus, the tests
	// matching a pattern under a folder, each said to pass or fail.
	suite []string
	// packages, where the language divides an estate into packages, runs
	// the tests of those the paths named lie in, in the estate at dir — a
	// folder, every package under it; nil where nothing names any.
	packages func(dir string, paths []string) []string
	// timeout, where the language's runner stops a run of its own sooner
	// than the framework would, is cmd told to run as long as within.
	timeout func(cmd []string, within time.Duration) []string
	only    func(names []string) []string
	focus   func(pattern, path string) []string
	// build builds the whole estate, running nothing; check checks the files named, in a
	// moment, running nothing; format writes them in the one form.
	build  []string
	check  func(files []string) []string
	format func(files []string) []string
	// tests, for Go alone, is how a test is declared, its last group the
	// test's name: read only where a test file does not parse, which its
	// build then says. Every other language's tests are read from its tree.
	tests *regexp.Regexp
	// noneRan, for a runner that writes no report, is how it says it ran
	// no test at all; which tests failed is read from the report alone.
	noneRan *regexp.Regexp
	// libraries is the folders of the source of the libraries an estate in
	// it uses, which an agent may read.
	libraries func() []string
	// report, where the runner writes one for machines, runs the tests
	// named and reads how each ended: what every step that must know which
	// test failed reads, in place of the runner's prose.
	report *report
	// servers are the language servers that may say what is wrong with a
	// file of it, the first installed taken: each the command that starts
	// it speaking on its standard streams.
	servers [][]string
	// probe asks the language's own tool its version: run where the
	// framework and the agents run the estate's commands, it says whether
	// the tool runs there at all, before anything is spent on a model.
	probe []string
}

// languages is every language the framework knows, in the order an
// estate's marks are tried.
var languages = []language{
	{
		name: "go test", probe: []string{"go", "version"}, marks: []string{"go.mod"}, exts: []string{".go"},
		suite:    []string{"go", "test", "-count=1", "./..."},
		packages: goPackagesNamed,
		timeout:  goTimeout,
		only: func(n []string) []string {
			return []string{"go", "test", "-count=1", "-run", "^(" + strings.Join(n, "|") + ")$", "./..."}
		},
		focus: func(pattern, path string) []string {
			return []string{"go", "test", "-count=1", "-v", "-run", pattern, "./" + strings.TrimPrefix(filepath.ToSlash(filepath.Clean(path)), "./") + "/..."}
		},
		report: &report{cmd: func(n []string, _, dir string) []string {
			pkgs, _ := goPackagesOf(dir, n)
			return append([]string{"go", "test", "-json", "-count=1", "-run", "^(" + strings.Join(n, "|") + ")$"}, pkgs...)
		}, all: func(paths []string, _, dir string) []string {
			pkgs := goPackageDirs(dir, paths)
			if len(pkgs) == 0 {
				pkgs = []string{"./..."}
			}
			return append([]string{"go", "test", "-json", "-count=1"}, pkgs...)
		}, read: testrun.ReadGo, again: goAgain},
		build: []string{"go", "build", "./..."}, check: goBuild, format: gofmt,
		libraries: goLibraries,
		servers:   [][]string{{"gopls"}},
		tests:     regexp.MustCompile(`(?m)^func ((?:Test|Fuzz)\w*)\(`), // what -run runs: tests, and fuzz tests on their seeds
		noneRan:   regexp.MustCompile(`\[no tests to run\]|\[no test files\]`),
	},
	{
		name: "pytest", probe: []string{"python3", "--version"}, marks: []string{"pyproject.toml", "pytest.ini", "setup.py"}, exts: []string{".py"},
		suite: []string{"python3", "-m", "pytest", "-q"},
		only: func(n []string) []string {
			return []string{"python3", "-m", "pytest", "-q", "-k", strings.Join(n, " or ")}
		},
		focus: func(pattern, path string) []string {
			return []string{"python3", "-m", "pytest", "-q", "-k", pattern, path}
		},
		report: &report{cmd: func(n []string, file, _ string) []string {
			return []string{"python3", "-m", "pytest", "-q", "-p", "no:cacheprovider", "-k", strings.Join(n, " or "), "--junitxml=" + file}
		}, all: func(_ []string, file, _ string) []string {
			return []string{"python3", "-m", "pytest", "-q", "-p", "no:cacheprovider", "--junitxml=" + file}
		}, read: testrun.ReadJUnit},
		check: func(files []string) []string {
			return append([]string{"python3", "-m", "py_compile"}, files...)
		},
		servers: [][]string{{"pyright-langserver", "--stdio"}, {"basedpyright-langserver", "--stdio"}, {"pylsp"}},
		noneRan: regexp.MustCompile(`(?m)^Ran 0 tests|no tests ran`),
	},
	{
		name: "node --test", probe: []string{"node", "--version"}, marks: []string{"package.json"}, exts: []string{".js", ".cjs", ".mjs", ".ts", ".tsx", ".jsx"},
		suite: []string{"node", "--test"},
		only: func(n []string) []string {
			out := []string{"node", "--test"}
			for _, name := range n {
				out = append(out, "--test-name-pattern="+regexp.QuoteMeta(name))
			}
			return out
		},
		focus: func(pattern, path string) []string {
			return []string{"node", "--test", "--test-name-pattern=" + pattern, path}
		},
		report: &report{cmd: func(n []string, file, _ string) []string {
			out := []string{"node", "--test", "--test-reporter=spec", "--test-reporter-destination=stdout", "--test-reporter=junit", "--test-reporter-destination=" + file}
			for _, name := range n {
				out = append(out, "--test-name-pattern="+regexp.QuoteMeta(name))
			}
			return out
		}, all: func(_ []string, file, _ string) []string {
			return []string{"node", "--test", "--test-reporter=spec", "--test-reporter-destination=stdout", "--test-reporter=junit", "--test-reporter-destination=" + file}
		}, read: testrun.ReadJUnit},
		check: func(files []string) []string {
			if len(files) != 1 || slices.Contains([]string{".ts", ".tsx", ".jsx"}, strings.ToLower(filepath.Ext(files[0]))) {
				return nil // node checks one script at a time, and none it would have to compile
			}
			return []string{"node", "--check", files[0]}
		},
		servers: [][]string{{"typescript-language-server", "--stdio"}},
		noneRan: regexp.MustCompile(`(?m)^\S*\s*tests 0\s*$`),
	},
	{
		name: "cargo test", probe: []string{"cargo", "--version"}, marks: []string{"Cargo.toml"}, exts: []string{".rs"},
		suite:   []string{"cargo", "test"},
		servers: [][]string{{"rust-analyzer"}},
		noneRan: regexp.MustCompile(`(?m)^running 0 tests`),
	},
	{
		name: "gradle test", probe: []string{"gradle", "--version"}, marks: []string{"build.gradle", "build.gradle.kts", "pom.xml"}, exts: []string{".java", ".kt", ".kts"},
		noneRan: regexp.MustCompile(`No tests found`),
	},
}

// languageOfEstate is the language an estate's marks say it is in.
func languageOfEstate(repo string) (language, bool) {
	for _, l := range languages {
		for _, m := range l.marks {
			if _, err := os.Stat(filepath.Join(repo, m)); err == nil {
				return l, true
			}
		}
	}
	return language{}, false
}

// languageOfFile is the language a file is written in, by its extension.
func languageOfFile(file string) (language, bool) {
	ext := strings.ToLower(filepath.Ext(file))
	for _, l := range languages {
		if slices.Contains(l.exts, ext) {
			return l, true
		}
	}
	return language{}, false
}

// quickCheck is the check of the files named in the language of the first
// of them that has one, of that language's files among them.
func quickCheck(files []string) []string {
	for _, f := range files {
		l, ok := languageOfFile(f)
		if !ok || l.check == nil {
			continue
		}
		var mine []string
		for _, g := range files {
			if lg, ok := languageOfFile(g); ok && lg.name == l.name {
				mine = append(mine, g)
			}
		}
		return l.check(mine)
	}
	return nil
}

// testsIn is the names of the tests a file declares: read from its syntax
// tree (Python, JavaScript, TypeScript, Rust, Java, Kotlin; Go by go/ast in
// declaredTests), and by a pattern only for a Go file that does not parse.
func testsIn(file, content string) []string {
	if names, ok := reader.Tests(file, []byte(content)); ok {
		return names
	}
	l, ok := languageOfFile(file)
	if !ok || l.tests == nil {
		return nil
	}
	var out []string
	for _, m := range l.tests.FindAllStringSubmatch(content, -1) {
		out = append(out, m[len(m)-1])
	}
	return out
}

// goLibraries is where the source of the modules a Go estate uses is kept,
// and the standard library's.
var goLibraries = sync.OnceValue(func() []string {
	out, err := exec.Command("go", "env", "GOMODCACHE", "GOROOT").Output()
	if err != nil {
		return nil
	}
	var dirs []string
	for _, l := range strings.Fields(string(out)) {
		dirs = append(dirs, filepath.Clean(l))
	}
	return dirs
})

// scopeLanguage is the language of the first file of a scope that is in one.
func scopeLanguage(scope []string) (language, bool) {
	for _, f := range scope {
		if l, ok := languageOfFile(f); ok {
			return l, true
		}
	}
	return language{}, false
}

// nothingRan says a run of the tests named shows that none of them ran:
// none is named in what it said, and it says, in a language's words, that
// it ran nothing.
func nothingRan(out string, names []string) bool {
	if slices.ContainsFunc(names, func(n string) bool { return strings.Contains(out, n) }) {
		return false
	}
	return slices.ContainsFunc(languages, func(l language) bool { return l.noneRan != nil && l.noneRan.MatchString(out) })
}

// goTimeout is a go test command told to run as long as within: go test
// stops a package's tests after ten minutes of its own, and this
// framework's took longer on the server's one core (12-06), failing a unit
// on the suite and not on its work.
func goTimeout(cmd []string, within time.Duration) []string {
	if len(cmd) < 2 || cmd[0] != "go" || cmd[1] != "test" || slices.ContainsFunc(cmd, func(a string) bool { return strings.HasPrefix(a, "-timeout") }) {
		return cmd
	}
	return slices.Concat(cmd[:2], []string{"-timeout=" + within.String()}, cmd[2:])
}

// bounded is cmd told to run as long as within, where the language's
// runner would stop it sooner.
func (l language) bounded(cmd []string, within time.Duration) []string {
	if l.timeout == nil {
		return cmd
	}
	return l.timeout(cmd, within)
}

// goPackagesNamed is go test of the packages the paths lie in; nil where
// no path is Go's.
func goPackagesNamed(dir string, paths []string) []string {
	if pkgs := goPackageDirs(dir, paths); len(pkgs) > 0 {
		return append([]string{"go", "test", "-count=1"}, pkgs...)
	}
	return nil
}

// goPackageDirs is the packages the paths lie in, in the estate at dir: a
// .go file's folder, and a folder's — a path ending in "/", as a scope
// names one — every package, where it holds Go.
func goPackageDirs(dir string, paths []string) []string {
	var pkgs []string
	for _, p := range paths {
		folder := strings.HasSuffix(filepath.ToSlash(p), "/")
		p = filepath.ToSlash(filepath.Clean(p))
		var pkg string
		switch {
		case strings.HasSuffix(p, ".go"):
			pkg = "./" + filepath.ToSlash(filepath.Dir(p))
		case folder && holdsGo(filepath.Join(dir, filepath.FromSlash(p))):
			pkg = "./" + p + "/..."
		default:
			continue
		}
		pkg = strings.Replace(pkg, "/./", "/", 1)
		if pkg == "./." {
			pkg = "."
		}
		if !slices.Contains(pkgs, pkg) {
			pkgs = append(pkgs, pkg)
		}
	}
	slices.Sort(pkgs)
	return pkgs
}

// holdsGo says whether a .go file lies anywhere under folder.
func holdsGo(folder string) bool {
	found := false
	_ = filepath.WalkDir(folder, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".go") {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}
