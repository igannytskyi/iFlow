package estate

import (
	"os"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/igannytskyi/iflow/internal/estate/reader"
)

// TestExample is one test beside paths, whole: the one that builds most on
// the helpers the tests there declare — how a test in that folder sets up
// what it judges — the shorter of two that build on as many, within budget
// tokens, or "" where no test builds on any. An outline says what helpers
// there are; an example says how they are put together, which a model
// otherwise works out by reading what they are built on.
//
// A test is a function the file declares as one: in Go, Test… in a _test.go
// file; elsewhere, what reader.Tests finds, where the test is a declared
// function and not a call.
func (r *Repo) TestExample(paths []string, budget int) string {
	dirs := map[string]bool{}
	for _, p := range paths {
		if strings.HasSuffix(p, "/") {
			dirs[strings.TrimSuffix(p, "/")] = true
		} else {
			dirs[path.Dir(p)] = true
		}
	}
	type file struct {
		rel   string
		src   []byte
		read  reader.File
		tests []string
	}
	var files []file
	helpers := map[string]bool{}
	for _, s := range r.Sources() {
		if !dirs[path.Dir(s)] || slices.Contains(paths, s) {
			continue
		}
		src, err := os.ReadFile(r.abs(s))
		if err != nil {
			continue
		}
		tests, known := reader.Tests(s, src)
		goTest := strings.HasSuffix(s, "_test.go")
		if !goTest && (!known || len(tests) == 0) {
			continue
		}
		f := file{rel: s, src: src, read: reader.Read(s, src)}
		for _, sym := range f.read.Symbols {
			if goTest && goTestName(sym.Name) || slices.Contains(tests, sym.Name) {
				f.tests = append(f.tests, sym.Name)
			} else {
				helpers[sym.Name] = true
			}
		}
		files = append(files, f)
	}
	var best, from string
	most := 0
	for _, f := range files {
		for _, sym := range f.read.Symbols {
			if !slices.Contains(f.tests, sym.Name) {
				continue
			}
			var used []string
			for _, c := range f.read.Calls {
				if c.Line >= sym.Start && c.Line <= sym.End && helpers[c.Name] && !slices.Contains(used, c.Name) {
					used = append(used, c.Name)
				}
			}
			body := lines(f.src, sym.Start, sym.End)
			if Tokens(body) > budget || len(used) == 0 {
				continue
			}
			if len(used) > most || len(used) == most && len(body) < len(best) {
				best, from, most = body, f.rel, len(used)
			}
		}
	}
	if best == "" {
		return ""
	}
	return from + ":\n" + best
}

// goTestName says whether name is one go test runs: Test, then nothing or
// a character that is not a lower-case letter.
func goTestName(name string) bool {
	rest, ok := strings.CutPrefix(name, "Test")
	if !ok {
		return false
	}
	r, _ := utf8.DecodeRuneInString(rest)
	return rest == "" || !unicode.IsLower(r)
}

// lines is the lines from to to of src, 1-based and inclusive, with the
// comment just above from (or attribute, as Rust writes #[test]).
func lines(src []byte, from, to int) string {
	all := strings.Split(string(src), "\n")
	if from < 1 || to > len(all) || from > to {
		return ""
	}
	start := from - 1
	for start > 0 && (strings.HasPrefix(strings.TrimSpace(all[start-1]), "//") || strings.HasPrefix(strings.TrimSpace(all[start-1]), "#")) {
		start--
	}
	return strings.Join(all[start:to], "\n") + "\n"
}
