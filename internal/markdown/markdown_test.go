package markdown

import (
	"reflect"
	"strings"
	"testing"
)

func TestMarkdownIsReadAsBlocks(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   string
		want []Block
	}{
		{"a paragraph joins its lines", "one\ntwo\n\nthree",
			[]Block{{Kind: Paragraph, Text: "one two"}, {Kind: Paragraph, Text: "three"}}},
		{"headings keep their level", "# Title\n## Goals\n### R1",
			[]Block{{Kind: Heading, Level: 1, Text: "Title"}, {Kind: Heading, Level: 2, Text: "Goals"}, {Kind: Heading, Level: 3, Text: "R1"}}},
		{"a hash with no space is prose", "#tag here",
			[]Block{{Kind: Paragraph, Text: "#tag here"}}},
		{"points, bulleted and numbered", "- **one**\n* two\n12. three",
			[]Block{{Kind: Point, Mark: "•", Text: "one"}, {Kind: Point, Mark: "•", Text: "two"}, {Kind: Point, Mark: "12.", Text: "three"}}},
		{"a year is not a point", "2026. was a year",
			[]Block{{Kind: Paragraph, Text: "2026. was a year"}}},
		{"code keeps its lines", "```go\n  x := 1\n\ny := 2\n```",
			[]Block{{Kind: Code, Text: "  x := 1\n\ny := 2"}}},
		{"a fence never closed holds the rest", "```\na",
			[]Block{{Kind: Code, Text: "a"}}},
		{"a short line ending in a colon is a label", "Edge cases:",
			[]Block{{Kind: Label, Text: "Edge cases:"}}},
		{"a table without its rule", "| a | **b** |\n|---|:-:|\n| 1 | 2 |\nafter",
			[]Block{{Kind: Table, Rows: [][]string{{"a", "b"}, {"1", "2"}}}, {Kind: Paragraph, Text: "after"}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := Parse(strings.Split(tc.in, "\n")); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Parse(%q) = %+v, want %+v", tc.in, got, tc.want)
			}
		})
	}
}
