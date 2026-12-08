package language

import (
	"regexp"
	"strings"

	"github.com/igannytskyi/iflow/internal/testrun"
)

var python = Language{
	Name: "pytest", Probe: []string{"python3", "--version"}, Tools: []string{"python3"}, Marks: []string{"pyproject.toml", "pytest.ini", "setup.py"}, Exts: []string{".py"},
	Suite: []string{"python3", "-m", "pytest", "-q"},
	Only: func(n []string) []string {
		return []string{"python3", "-m", "pytest", "-q", "-k", strings.Join(n, " or ")}
	},
	Focus: func(pattern, path string) []string {
		return []string{"python3", "-m", "pytest", "-q", "-k", pattern, path}
	},
	Report: &Report{
		Cmd: func(n []string, file, _ string) []string {
			return []string{"python3", "-m", "pytest", "-q", "-p", "no:cacheprovider", "-k", strings.Join(n, " or "), "--junitxml=" + file}
		},
		All: func(_ []string, file, _ string) []string {
			return []string{"python3", "-m", "pytest", "-q", "-p", "no:cacheprovider", "--junitxml=" + file}
		},
		Read: testrun.ReadJUnit,
	},
	Check: func(files []string) []string {
		return append([]string{"python3", "-m", "py_compile"}, files...)
	},
	Servers: [][]string{{"pyright-langserver", "--stdio"}, {"basedpyright-langserver", "--stdio"}, {"pylsp"}},
	NoneRan: regexp.MustCompile(`(?m)^Ran 0 tests|no tests ran`),
	// pytest collects nothing below a conftest that ignores everything.
	Shelter: map[string]string{"conftest.py": "# The records of changes carried through iFlow, with copies of their\n" +
		"# candidates: nothing here is the estate's to collect.\ncollect_ignore_glob = [\"*\"]\n"},
}
