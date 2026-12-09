package architecture

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode"
)

// The rules of names in docs/code.md, checked over every Go file of the
// module and every file of configuration.

// lowerWords is lower-case words joined by underscores: a file's name, a
// key of what this framework writes or reads as its own.
var lowerWords = regexp.MustCompile(`^[a-z0-9]+(_[a-z0-9]+)*$`)

// meaningless are names that say nothing of what is in them.
var meaningless = []string{"util", "utils", "common", "helper", "helpers", "misc", "types", "stuff"}

// A file's name is lower-case words joined by underscores, and none says
// nothing of what it holds.
func TestEveryFileIsNamedInLowerWords(t *testing.T) {
	for _, p := range goFiles(t) {
		stem := strings.TrimSuffix(filepath.Base(p), ".go")
		if !lowerWords.MatchString(stem) {
			t.Errorf("%s: a file is named in lower-case words joined by underscores", p)
		}
		for _, w := range strings.Split(strings.TrimSuffix(stem, "_test"), "_") {
			if isMeaningless(w) {
				t.Errorf("%s: %q says nothing of what the file holds", p, w)
			}
		}
	}
	for _, dir := range packageDirs(t) {
		if isMeaningless(filepath.Base(dir)) {
			t.Errorf("%s: %q says nothing of what the package gives", dir, filepath.Base(dir))
		}
	}
}

func isMeaningless(w string) bool {
	for _, m := range meaningless {
		if w == m {
			return true
		}
	}
	return false
}

// packageDirs is every directory of the module that holds Go.
func packageDirs(t *testing.T) []string {
	t.Helper()
	seen := map[string]bool{}
	var out []string
	for _, p := range goFiles(t) {
		if d := filepath.Dir(p); !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	return out
}

// A Go name is MixedCaps, never with an underscore; a receiver is named the
// same on every method of its type; a test's name is a sentence of what it
// holds, at least three words.
func TestEveryGoNameIsInOneStyle(t *testing.T) {
	receivers := map[string]map[string]string{} // type → receiver → where first
	for _, p := range goFiles(t) {
		fs := token.NewFileSet()
		f, err := parser.ParseFile(fs, p, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.FuncDecl:
				underscored(t, fs, x.Name)
				if x.Recv == nil && strings.HasSuffix(p, "_test.go") && strings.HasPrefix(x.Name.Name, "Test") && x.Name.Name != "TestMain" {
					if words := capitals(strings.TrimPrefix(x.Name.Name, "Test")); words < 3 {
						t.Errorf("%s: %s is not a sentence of what the test holds", fs.Position(x.Pos()), x.Name.Name)
					}
				}
				if x.Recv != nil && len(x.Recv.List) == 1 && len(x.Recv.List[0].Names) == 1 {
					typ := filepath.Dir(p) + "." + typeName(x.Recv.List[0].Type)
					name := x.Recv.List[0].Names[0].Name
					if receivers[typ] == nil {
						receivers[typ] = map[string]string{}
					}
					if _, ok := receivers[typ][name]; !ok {
						receivers[typ][name] = fs.Position(x.Pos()).String()
					}
				}
			case *ast.TypeSpec:
				underscored(t, fs, x.Name)
			case *ast.ValueSpec:
				for _, n := range x.Names {
					underscored(t, fs, n)
				}
			}
			return true
		})
	}
	for typ, names := range receivers {
		if len(names) > 1 {
			t.Errorf("%s has a receiver of more than one name: %v", typ, names)
		}
	}
}

func underscored(t *testing.T, fs *token.FileSet, id *ast.Ident) {
	t.Helper()
	if id.Name != "_" && strings.Contains(id.Name, "_") {
		t.Errorf("%s: %s is MixedCaps, never with an underscore", fs.Position(id.Pos()), id.Name)
	}
}

func typeName(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.StarExpr:
		return typeName(x.X)
	case *ast.IndexExpr:
		return typeName(x.X)
	case *ast.IndexListExpr:
		return typeName(x.X)
	case *ast.Ident:
		return x.Name
	}
	return ""
}

func capitals(s string) int {
	n := 0
	for _, r := range s {
		if unicode.IsUpper(r) || unicode.IsDigit(r) {
			n++
		}
	}
	return n
}

// A key of what the framework writes or reads as its own is lower-case
// words joined by underscores, in its configuration and in every JSON tag;
// a key no system's format would hold — a space in it — is nobody's.
func TestEveryKeyIsInLowerWords(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join("config", "*.json"))
	for _, p := range files {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		var v any
		if err := json.Unmarshal(b, &v); err != nil {
			t.Fatal(err)
		}
		keys(v, func(k string, why bool) {
			if !why && !lowerWords.MatchString(k) && !isModelName(k) {
				t.Errorf("%s: key %q is not lower-case words joined by underscores", p, k)
			}
		}, false)
	}
	tag := regexp.MustCompile(`json:"([^",]*)`)
	for _, p := range goFiles(t) {
		fs := token.NewFileSet()
		f, err := parser.ParseFile(fs, p, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if fl, ok := n.(*ast.Field); ok && fl.Tag != nil {
				if m := tag.FindStringSubmatch(fl.Tag.Value); m != nil && strings.ContainsRune(m[1], ' ') {
					t.Errorf("%s: JSON key %q holds a space", fs.Position(fl.Pos()), m[1])
				}
			}
			return true
		})
	}
}

// isModelName is a key that names a model or a provider, as that one's
// owner spells it: deepseek-chat, z-ai/glm-5.
func isModelName(k string) bool { return strings.ContainsAny(k, "-/.:") }

// keys calls see with every key of v; why says the key is within a "why",
// whose keys are the dotted paths of the values they give reasons for.
func keys(v any, see func(k string, why bool), why bool) {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			see(k, why)
			keys(e, see, why || k == "why")
		}
	case []any:
		for _, e := range x {
			keys(e, see, why)
		}
	}
}
