package ui

import (
	"testing"

	"github.com/igannytskyi/iflow/internal/screen/workspace"
)

// A task is listed by what the person wrote, not by the author's statement
// of it in the domain's words.
func TestATaskIsListedInThePersonsOwnWords(t *testing.T) {
	c := &workspace.Change{Items: []*workspace.Item{
		{Kind: "Intent", ID: "INT-1", Fields: []workspace.Field{{Name: "Statement", Value: "A change that lists one artifact"}}},
		{Kind: "Crossing", ID: "record #1", Fields: []workspace.Field{{Name: "Stage", Value: "intent"}, {Name: "Note", Value: "i want the full diff at the end"}}},
	}}
	if got := taskTitle(c); got != "i want the full diff at the end" {
		t.Errorf("listed as %q", got)
	}
	c.Items = c.Items[:1]
	if got := taskTitle(c); got != "A change that lists one artifact" {
		t.Errorf("without the record, listed as %q", got)
	}
}
