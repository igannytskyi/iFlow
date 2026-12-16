package chat

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/igannytskyi/iflow/internal/method/artifact"
	"github.com/igannytskyi/iflow/internal/method/meta"
	"github.com/igannytskyi/iflow/internal/tuning"
)

// What the model is handed about a subject is bounded, in runes, by the
// bounds' parts: enough to talk about it, never the whole estate.

// AboutTask is what a task has written about itself: its specification,
// its plan, its units, its record, and how each unit's last run ended,
// within bounds; their defaults where zero.
func AboutTask(dir string, bounds tuning.Chat) string {
	l := bounds.Filled()
	var b section
	b.add("The task's specification (change.md)", read(filepath.Join(dir, "change.md")), l.Spec)
	b.add("Its plan (plan.md)", read(filepath.Join(dir, "plan.md")), l.Plan)
	units, _ := filepath.Glob(filepath.Join(dir, "units", "*.md"))
	sort.Strings(units)
	for _, u := range units {
		b.add("Unit "+strings.TrimSuffix(filepath.Base(u), ".md"), read(u), l.Unit)
	}
	if record, err := artifact.ReadRecord(dir); err == nil && len(record) > 0 {
		before, since := artifact.SinceWritten(record)
		now := tailRunes(crossings(since), l.Record)
		b.add("Its record since its specification was last written, newest last", now, l.Record)
		b.add("Its record before that, newest last: of versions written over since, and of the project as it was then — not what stands now",
			tailRunes(crossings(before), max(0, l.Record-len([]rune(now)))), l.Record)
	} else {
		b.add("Its record (record.md), newest last", tailRunes(read(filepath.Join(dir, "record.md")), l.Record), l.Record)
	}
	cands, _ := filepath.Glob(filepath.Join(dir, artifact.CandidatesDir, "*", "trace.jsonl"))
	sort.Strings(cands)
	for _, c := range cands {
		b.add("How "+filepath.Base(filepath.Dir(c))+" ended (last steps of its trace)", tailLines(read(c), l.TraceLines), l.Trace)
	}
	return clip(b.String(), l.AboutTask)
}

// AboutProject is what a project says about itself: its readme, the
// person's decisions, and its tasks, each named with where it stands,
// within bounds; their defaults where zero.
func AboutProject(repo string, tasks []string, bounds tuning.Chat) string {
	l := bounds.Filled()
	var b section
	b.add("The project", filepath.Base(repo), len(filepath.Base(repo)))
	for _, name := range []string{"README.md", "AGENTS.md"} {
		b.add(name, read(filepath.Join(repo, name)), l.Document)
	}
	b.add("The person's decisions", read(filepath.Join(repo, "changes", "decisions.md")), l.Decisions)
	b.add("Its tasks, newest first", strings.Join(tasks, "\n"), l.Tasks)
	return clip(b.String(), l.AboutProject)
}

// crossings is a record as lines, each with its day, its stage and what it
// says.
func crossings(record []meta.Crossing) string {
	var b strings.Builder
	for _, c := range record {
		fmt.Fprintf(&b, "- %s %s: %s\n", c.At, c.Stage, c.Note)
	}
	return b.String()
}

type section struct{ strings.Builder }

func (s *section) add(title, text string, limit int) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	s.WriteString("## " + title + "\n\n" + clip(text, limit) + "\n\n")
}

func read(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(b)
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "\n[… cut]"
}

func tailRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return "[…]\n" + string(r[len(r)-n:])
}

func tailLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
