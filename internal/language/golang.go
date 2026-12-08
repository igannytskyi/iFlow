package language

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/igannytskyi/iflow/internal/sandbox"
	"github.com/igannytskyi/iflow/internal/testrun"
)

var golang = Language{
	Name: "go test", Probe: []string{"go", "version"}, Tools: []string{"go", "gofmt"}, Marks: []string{"go.mod"}, Exts: []string{".go"},
	Suite:    []string{"go", "test", "-count=1", "./..."},
	Packages: goPackagesNamed,
	Timeout:  goTimeout,
	Only: func(n []string) []string {
		return []string{"go", "test", "-count=1", "-run", "^(" + strings.Join(n, "|") + ")$", "./..."}
	},
	Focus: func(pattern, path string) []string {
		return []string{"go", "test", "-count=1", "-v", "-run", pattern, "./" + strings.TrimPrefix(filepath.ToSlash(filepath.Clean(path)), "./") + "/..."}
	},
	Report: &Report{
		Cmd: func(n []string, _, dir string) []string {
			pkgs, _ := goPackagesOf(dir, n)
			return append([]string{"go", "test", "-json", "-count=1", "-run", "^(" + strings.Join(n, "|") + ")$"}, pkgs...)
		},
		All: func(paths []string, _, dir string) []string {
			pkgs := goPackageDirs(dir, paths)
			if len(pkgs) == 0 {
				pkgs = []string{"./..."}
			}
			return append([]string{"go", "test", "-json", "-count=1"}, pkgs...)
		},
		Read: testrun.ReadGo, Text: testrun.GoText, Again: goAgain,
	},
	Build: []string{"go", "build", "./..."}, Check: goBuild, Format: gofmt,
	Tests:     goTests,
	TestDecl:  regexp.MustCompile(`(?m)^func ((?:Test|Fuzz)\w*)\(`), // what -run runs: tests, and fuzz tests on their seeds
	NoneRan:   regexp.MustCompile(`\[no tests to run\]|\[no test files\]`),
	Libraries: goLibraries,
	Servers:   [][]string{{"gopls"}},
	// A module of its own is outside the estate's ./... .
	Shelter: map[string]string{"go.mod": "// The records of changes carried through iFlow, with copies of their\n" +
		"// candidates. A module of its own, so that the estate's go test ./...\n" +
		"// does not build what is kept here.\nmodule iflow.changes\n"},
}

// goTests is the tests a Go file declares, by go/parser: every top-level
// function named Test or Fuzz that takes *testing.T or *testing.F.
func goTests(file string, src []byte) ([]string, error) {
	f, err := parser.ParseFile(token.NewFileSet(), file, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Type.Params == nil || len(fn.Type.Params.List) != 1 {
			continue
		}
		name := fn.Name.Name
		want := ""
		switch {
		case strings.HasPrefix(name, "Test"):
			want = "T"
		case strings.HasPrefix(name, "Fuzz"):
			want = "F"
		default:
			continue
		}
		if star, ok := fn.Type.Params.List[0].Type.(*ast.StarExpr); ok {
			if sel, ok := star.X.(*ast.SelectorExpr); ok && sel.Sel.Name == want {
				out = append(out, name)
			}
		}
	}
	return out, nil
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

// gofmt writes the Go files named in gofmt's form; nil where none is Go.
func gofmt(files []string) []string {
	var goFiles []string
	for _, f := range files {
		if strings.HasSuffix(f, ".go") {
			goFiles = append(goFiles, f)
		}
	}
	if len(goFiles) == 0 {
		return nil
	}
	return append([]string{"gofmt", "-w"}, goFiles...)
}

// goBuild builds the packages holding the Go files named, their tests
// apart, and has the compiler say every error it finds; nil where none is
// Go.
func goBuild(files []string) []string {
	cmd := []string{"go", "build", "-gcflags=-e"}
	seen := map[string]bool{}
	for _, f := range files {
		if !strings.HasSuffix(f, ".go") || strings.HasSuffix(f, "_test.go") {
			continue
		}
		if d := "./" + filepath.ToSlash(filepath.Dir(f)); !seen[d] {
			seen[d] = true
			cmd = append(cmd, d)
		}
	}
	if len(seen) == 0 {
		return nil
	}
	return cmd
}

// goPackagesOf is the packages under dir whose test files declare the
// tests named, as `go test ./...` finds them — a folder of the module, not
// testdata, not hidden, not one beginning with an underscore, not another
// module — each as ./path; and whether every name was found in one. A run
// of named tests is the run of those packages alone: what `./...` would
// build, vet and link besides runs none of them, and costs the most of a
// run in a large estate. Where a name is found nowhere, the run is of
// ./..., so that go test, not this reading, says it is not there; and so
// where a test file does not parse.
func goPackagesOf(dir string, names []string) ([]string, bool) {
	want := map[string]bool{}
	for _, n := range names {
		want[n] = true
	}
	found := map[string]bool{}
	pkgs := map[string]bool{}
	broken := false
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			base := d.Name()
			if path != dir && (base == "testdata" || base == "vendor" || strings.HasPrefix(base, ".") || strings.HasPrefix(base, "_") || regular(filepath.Join(path, "go.mod"))) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), "_test.go") || strings.HasPrefix(d.Name(), ".") || strings.HasPrefix(d.Name(), "_") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		tests, err := goTests(path, src)
		if err != nil {
			broken = true // its package does not build; go test, over all, says why
			return filepath.SkipAll
		}
		for _, t := range tests {
			if want[t] {
				found[t] = true
				rel, _ := filepath.Rel(dir, filepath.Dir(path))
				pkgs["./"+filepath.ToSlash(rel)] = true
			}
		}
		return nil
	})
	if broken || len(found) < len(want) || len(pkgs) == 0 {
		return []string{"./..."}, false
	}
	out := make([]string, 0, len(pkgs))
	for p := range pkgs {
		out = append(out, strings.TrimSuffix(p, "/."))
	}
	slices.Sort(out)
	return out, true
}

// goAgain builds once the test binary of the package the tests named are
// in, so that the runs after the first — a test that panics ends its run,
// and the tests after it are run again — run it rather than build and link
// it again each time: the same binary, in the package's folder, as go test
// runs it. Tests in more than one package are built as the first run was.
func goAgain(ctx context.Context, dir string, names []string) (func([]string) (string, []string), func(), bool) {
	pkgs, ok := goPackagesOf(dir, names)
	if !ok || len(pkgs) != 1 {
		return nil, nil, false
	}
	tmp, err := os.MkdirTemp("", "iflow-test-*")
	if err != nil {
		return nil, nil, false
	}
	done := func() { _ = os.RemoveAll(tmp) }
	bin := filepath.Join(tmp, "pkg.test")
	if built, _, _ := sandbox.Run(ctx, dir, sandbox.Resolve(dir, []string{"go", "test", "-c", "-o", bin, pkgs[0]})); !built || !regular(bin) {
		done()
		return nil, nil, false
	}
	at := filepath.Join(dir, filepath.FromSlash(pkgs[0]))
	return func(names []string) (string, []string) {
		return at, []string{"go", "tool", "test2json", "-p", pkgs[0], bin, "-test.v=test2json", "-test.count=1", "-test.run", "^(" + strings.Join(names, "|") + ")$"}
	}, done, true
}

func regular(p string) bool { st, err := os.Stat(p); return err == nil && st.Mode().IsRegular() }
