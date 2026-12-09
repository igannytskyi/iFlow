package architecture

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/igannytskyi/iflow/internal/language"
	"github.com/igannytskyi/iflow/internal/tooling"
)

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
