package flow

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/igannytskyi/iflow/internal/language"
	"github.com/igannytskyi/iflow/internal/method/artifact"
)

// profile is the estate's language as an estate runs it: its tests run by
// the estate's own test.sh where it keeps one — which then names it — and
// by the language's own runner where not; everything else the language's.
type profile struct {
	language.Language
	// quick checks the files named after an edit, each in its own
	// language: an estate may hold more than one.
	quick func(files []string) []string
}

// detect reads off the estate how its tests are run and what its language
// gives an agent. The second value says whether its tests can be run.
func detect(repo string) (profile, bool) {
	l, _ := language.OfEstate(repo)
	p := profile{Language: l, quick: language.QuickCheck}
	if fileExists(filepath.Join(repo, "test.sh")) {
		// The estate's own runner: with no arguments it runs every test,
		// with names it runs the tests of those names, one a name — each a
		// regular expression that matches the name it stands for.
		p.Name, p.Suite, p.Report = "test.sh", []string{"test.sh"}, nil // a script of the estate's own reports as it pleases
		p.Only = func(n []string) []string {
			out := []string{"test.sh"}
			for _, name := range n {
				out = append(out, regexp.QuoteMeta(name))
			}
			return out
		}
	}
	return p, len(p.Suite) > 0
}

func fileExists(p string) bool { st, err := os.Stat(p); return err == nil && st.Mode().IsRegular() }

// shown is a command as a record writes it: in backticks, whole.
func shown(cmd []string) string {
	parts := make([]string, len(cmd))
	for i, c := range cmd {
		parts[i] = c
		if strings.ContainsAny(c, " ") {
			parts[i] = "'" + c + "'"
		}
	}
	return "`" + strings.Join(parts, " ") + "`"
}

// shelter keeps the estate's own test runner out of the change folders. They
// hold copies of every candidate, tests among them, which a runner walking
// the estate would build and run as if they were the estate's — failing on
// tests written to fail before their change existed. Each runner is told in
// its own way; what is written is written once and never overwritten.
func shelter(changes string) error {
	for name, body := range map[string]string{
		// A module of its own is outside the estate's ./... in Go.
		"go.mod": "// The records of changes carried through iFlow, with copies of their\n" +
			"// candidates. A module of its own, so that the estate's go test ./...\n" +
			"// does not build what is kept here.\nmodule iflow.changes\n",
		// pytest collects nothing below a conftest that ignores everything.
		"conftest.py": "# The records of changes carried through iFlow, with copies of their\n" +
			"# candidates: nothing here is the estate's to collect.\ncollect_ignore_glob = [\"*\"]\n",
	} {
		p := filepath.Join(changes, name)
		if fileExists(p) {
			continue
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// decide keeps one decision of the person's, appended, never rewritten.
func decide(repo, change, decision string) error {
	dir := filepath.Join(repo, "changes")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	p := filepath.Join(dir, artifact.DecisionsFile)
	if !fileExists(p) {
		head := "# Decisions\n\nWhat the person who asks for changes here has decided, newest last. Every author of a specification is handed it.\n\n"
		if err := os.WriteFile(p, []byte(head), 0o644); err != nil {
			return err
		}
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = fmt.Fprintf(f, "- %s, in %s: %s\n", time.Now().Format("2006-01-02"), change, strings.ReplaceAll(strings.TrimSpace(decision), "\n", " "))
	return err
}

// decisions is what the person has decided before, the newest that fit in
// budget tokens.
func decisions(repo string, budget int) string {
	b, err := os.ReadFile(filepath.Join(repo, "changes", artifact.DecisionsFile))
	if err != nil {
		return ""
	}
	var lines []string
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, "- ") {
			lines = append(lines, l)
		}
	}
	out, used := []string{}, 0
	for i := len(lines) - 1; i >= 0 && used+len(lines[i])/4 <= budget; i-- {
		out = append([]string{lines[i]}, out...)
		used += len(lines[i]) / 4
	}
	return strings.Join(out, "\n")
}

// Settle closes an escalation of the change in dir by the person's decision,
// and keeps the decision with the others, so that no later author raises
// again what was settled once.
func Settle(repo, dir, ref, person, decision string) error {
	if err := artifact.Settle(dir, ref, person, decision); err != nil {
		return err
	}
	return decide(repo, filepath.Base(dir), "settled "+ref+": "+decision)
}
