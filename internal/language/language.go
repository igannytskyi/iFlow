// Package language is everything the framework knows of the languages an
// estate may be written in, each a plug-in of one shape: how an estate in
// it is recognised, how its tests are run and reported, how its code is
// built, checked and put in its one form, how a test is declared in it,
// and which language servers speak for it. The framework's core asks a
// Language and reads what it answers — commands to run and typed reports
// — and never names a language, a tool or a runner's wording itself.
package language

import (
	"context"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/igannytskyi/iflow/internal/estate/reader"
	"github.com/igannytskyi/iflow/internal/testrun"
)

// Language is one language, as the framework uses it. A field left empty
// is something the language does not have, or the framework does not yet
// know of it; nothing is guessed in its place.
type Language struct {
	// Name is the language's runner, as a record names it.
	Name string
	// Marks are files at an estate's root whose presence says it is in
	// this language; Exts are the extensions of its source files.
	Marks, Exts []string
	// Probe asks the language's own tool its version: run where the
	// estate's commands run, it says whether the tool runs there at all.
	Probe []string
	// Tools are the programs the language's commands call, each of which
	// must be installed where they run.
	Tools []string
	// Suite runs every test; Only, the tests named; Focus, the tests
	// matching a pattern under a folder.
	Suite []string
	Only  func(names []string) []string
	Focus func(pattern, path string) []string
	// Packages, where the language divides an estate into packages, runs
	// the tests of those the paths lie in, in the estate at dir; nil where
	// nothing names any.
	Packages func(dir string, paths []string) []string
	// Timeout, where the language's runner stops a run of its own sooner
	// than the framework would, is cmd told to run as long as within.
	Timeout func(cmd []string, within time.Duration) []string
	// Build builds the whole estate, running nothing; Check checks the
	// files named, in a moment, running nothing; Format writes them in the
	// language's one form.
	Build  []string
	Check  func(files []string) []string
	Format func(files []string) []string
	// Tests, where the language has a parser of its own here, is the tests
	// a file declares; where it has none, the estate's reader says.
	Tests func(file string, src []byte) ([]string, error)
	// TestDecl is how a test is declared, its last group the test's name:
	// read only where a test file does not parse, which its build says.
	TestDecl *regexp.Regexp
	// NoneRan, for a run with no report, is how the runner says it ran no
	// test at all.
	NoneRan *regexp.Regexp
	// Libraries is the folders of the source of the libraries an estate in
	// it uses, which an agent may read.
	Libraries func() []string
	// Report, where the runner writes one for machines, is how a run is
	// asked of it and read: what every step that must know which test
	// failed reads, in place of the runner's prose.
	Report *Report
	// Shelter is the files, by name, that keep the language's runner out
	// of a folder of the estate holding what is not the estate's own: the
	// change folders, with copies of every candidate, tests among them.
	Shelter map[string]string
	// Servers are the language servers that may say what is wrong with a
	// file of it, the first installed taken: each the command that starts
	// it speaking on its standard streams.
	Servers [][]string
}

// Report is how a language's runner is asked for a report of its tests,
// and how the report is read.
type Report struct {
	// Cmd runs the tests named, writing the report to file where the
	// runner writes one there.
	Cmd func(names []string, file, dir string) []string
	// All runs every test of the packages the paths lie in, or of the
	// whole suite where the language cannot tell them apart.
	All func(paths []string, file, dir string) []string
	// Read reads what the command wrote, and the file, in the copy dir.
	Read func(out []byte, file, dir string) (testrun.Report, error)
	// Text, where the report is what the runner said, is what it says for
	// people, out of the report.
	Text func(out []byte) string
	// Again, where given, readies the runs after the first in dir: what
	// was built for them is built once and run as often as they are. It
	// answers the command for the tests named and the folder it runs in,
	// and what removes what it built; false where it cannot.
	Again func(ctx context.Context, dir string, names []string) (cmd func(names []string) (string, []string), done func(), ok bool)
}

// known is every language the framework knows, in the order an estate's
// marks are tried.
var known = []Language{golang, python, node, rust, jvm}

// OfEstate is the language an estate's marks say it is in.
func OfEstate(repo string) (Language, bool) {
	for _, l := range known {
		for _, m := range l.Marks {
			if _, err := os.Stat(filepath.Join(repo, m)); err == nil {
				return l, true
			}
		}
	}
	return Language{}, false
}

// OfFile is the language a file is written in, by its extension.
func OfFile(file string) (Language, bool) {
	ext := strings.ToLower(filepath.Ext(file))
	for _, l := range known {
		if slices.Contains(l.Exts, ext) {
			return l, true
		}
	}
	return Language{}, false
}

// OfScope is the language of the first file of a scope that is in one.
func OfScope(scope []string) (Language, bool) {
	for _, f := range scope {
		if l, ok := OfFile(f); ok {
			return l, true
		}
	}
	return Language{}, false
}

// QuickCheck is the check of the files named in the language of the first
// of them that has one, of that language's files among them.
func QuickCheck(files []string) []string {
	for _, f := range files {
		l, ok := OfFile(f)
		if !ok || l.Check == nil {
			continue
		}
		var mine []string
		for _, g := range files {
			if lg, ok := OfFile(g); ok && lg.Name == l.Name {
				mine = append(mine, g)
			}
		}
		return l.Check(mine)
	}
	return nil
}

// TestsDeclared is the names of the tests a file declares: by its
// language's own parser where the framework has one, by the estate's
// reader where not, and by the language's pattern only for a file that
// does not parse.
func TestsDeclared(file string, src []byte) []string {
	l, ok := OfFile(file)
	if ok && l.Tests != nil {
		if names, err := l.Tests(file, src); err == nil {
			return names
		}
	} else if names, ok := reader.Tests(file, src); ok {
		return names
	}
	if !ok || l.TestDecl == nil {
		return nil
	}
	var out []string
	for _, m := range l.TestDecl.FindAllStringSubmatch(string(src), -1) {
		out = append(out, m[len(m)-1])
	}
	return out
}

// NothingRan says a run of the tests named, with no report, shows that
// none of them ran: none is named in what it said, and it says, in a
// language's words, that it ran nothing.
func NothingRan(out string, names []string) bool {
	if slices.ContainsFunc(names, func(n string) bool { return strings.Contains(out, n) }) {
		return false
	}
	return slices.ContainsFunc(known, func(l Language) bool { return l.NoneRan != nil && l.NoneRan.MatchString(out) })
}

// Bounded is cmd told to run as long as within, where the language's
// runner would stop it sooner.
func (l Language) Bounded(cmd []string, within time.Duration) []string {
	if l.Timeout == nil {
		return cmd
	}
	return l.Timeout(cmd, within)
}

// Server is the first of the language's servers installed here, or nil.
func (l Language) Server() []string {
	for _, s := range l.Servers {
		if p, err := exec.LookPath(s[0]); err == nil {
			return append([]string{p}, s[1:]...)
		}
	}
	return nil
}

// Shelters is the files of every language that keep its runner out of a
// folder: an estate may hold more than one language, and a folder kept
// from one runner is kept from all.
func Shelters() map[string]string {
	out := map[string]string{}
	for _, l := range known {
		maps.Copy(out, l.Shelter)
	}
	return out
}

// Known is every language the framework knows, each its own copy.
func Known() []Language { return slices.Clone(known) }
