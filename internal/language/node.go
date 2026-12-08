package language

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/igannytskyi/iflow/internal/testrun"
)

var node = Language{
	Name: "node --test", Probe: []string{"node", "--version"}, Tools: []string{"node"}, Marks: []string{"package.json"}, Exts: []string{".js", ".cjs", ".mjs", ".ts", ".tsx", ".jsx"},
	Suite: []string{"node", "--test"},
	Only: func(n []string) []string {
		return append([]string{"node", "--test"}, namePatterns(n)...)
	},
	Focus: func(pattern, path string) []string {
		return []string{"node", "--test", "--test-name-pattern=" + pattern, path}
	},
	Report: &Report{
		Cmd: func(n []string, file, _ string) []string {
			return append(nodeReporting(file), namePatterns(n)...)
		},
		All: func(_ []string, file, _ string) []string {
			return nodeReporting(file)
		},
		Read: testrun.ReadJUnit,
	},
	Check: func(files []string) []string {
		if len(files) != 1 || slices.Contains([]string{".ts", ".tsx", ".jsx"}, strings.ToLower(filepath.Ext(files[0]))) {
			return nil // node checks one script at a time, and none it would have to compile
		}
		return []string{"node", "--check", files[0]}
	},
	Servers: [][]string{{"typescript-language-server", "--stdio"}},
	NoneRan: regexp.MustCompile(`(?m)^\S*\s*tests 0\s*$`),
}

// nodeReporting is node's test runner telling people what it ran, and
// writing its JUnit report to file.
func nodeReporting(file string) []string {
	return []string{"node", "--test", "--test-reporter=spec", "--test-reporter-destination=stdout", "--test-reporter=junit", "--test-reporter-destination=" + file}
}

// namePatterns has node's runner run only the tests named.
func namePatterns(names []string) []string {
	var out []string
	for _, n := range names {
		out = append(out, "--test-name-pattern="+regexp.QuoteMeta(n))
	}
	return out
}
