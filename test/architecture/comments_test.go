package architecture

import (
	"go/parser"
	"go/token"
	"regexp"
	"testing"
)

// A comment states its rule, not the incident it came of: a date in one
// is a story that belongs in the history and the backlog.
func TestNoCommentTellsAnIncidentByItsDate(t *testing.T) {
	t.Parallel()
	date := regexp.MustCompile(`\b(20\d\d-)?(0[1-9]|1[0-2])-(0[1-9]|[12]\d|3[01])\b`)
	for _, file := range sources(t) {
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, g := range f.Comments {
			if m := date.FindString(g.Text()); m != "" {
				t.Errorf("%s: a comment tells of %s; state the rule it showed instead", file, m)
			}
		}
	}
}
