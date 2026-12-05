// Package markdown reads the forms of Markdown the method's documents are
// written in — headings, paragraphs, points, code, labels and tables — as
// blocks, for each screen to draw in its own way. It is not a reader of
// Markdown at large: what it does not know it reads as a paragraph.
package markdown

import "strings"

// Kind is what a block is.
type Kind int

const (
	Paragraph Kind = iota // lines of prose, joined
	Heading               // a line under #s; Level says how many
	Point                 // an item of a list; Mark is its bullet or number
	Code                  // a fenced block, its lines as written
	Label                 // a short line ending in a colon, naming what follows
	Table                 // rows of cells, the header first, its rule left out
)

// Block is one block of a document.
type Block struct {
	Kind  Kind
	Level int    // a heading's
	Mark  string // a point's: "•", or "3." for a numbered one
	Text  string // emphasis taken out; a code block's lines joined by "\n"
	Rows  [][]string
}

// Parse is the blocks of a document's lines, in order.
func Parse(lines []string) []Block {
	var out []Block
	var para, code []string
	var rows [][]string
	fenced := false
	flush := func() {
		if len(para) > 0 {
			out = append(out, Block{Kind: Paragraph, Text: Plain(strings.Join(para, " "))})
			para = nil
		}
		if len(rows) > 0 {
			out = append(out, Block{Kind: Table, Rows: rows})
			rows = nil
		}
	}
	for _, raw := range lines {
		l := strings.TrimSpace(raw)
		if strings.HasPrefix(l, "```") {
			flush()
			if fenced {
				out = append(out, Block{Kind: Code, Text: strings.Join(code, "\n")})
				code = nil
			}
			fenced = !fenced
			continue
		}
		if fenced {
			code = append(code, strings.TrimRight(raw, " \t"))
			continue
		}
		if strings.HasPrefix(l, "|") {
			if len(para) > 0 {
				flush()
			}
			if !isRule(l) {
				rows = append(rows, cells(l))
			}
			continue
		}
		if len(rows) > 0 {
			flush()
		}
		switch {
		case l == "":
			flush()
		case strings.HasPrefix(l, "#"):
			level := len(l) - len(strings.TrimLeft(l, "#"))
			if level > 6 || len(l) == level || l[level] != ' ' {
				para = append(para, l)
				continue
			}
			flush()
			out = append(out, Block{Kind: Heading, Level: level, Text: Plain(strings.TrimSpace(l[level:]))})
		case strings.HasPrefix(l, "- "), strings.HasPrefix(l, "* "):
			flush()
			out = append(out, Block{Kind: Point, Mark: "•", Text: Plain(l[2:])})
		case numbered(l):
			flush()
			n, rest, _ := strings.Cut(l, ". ")
			out = append(out, Block{Kind: Point, Mark: n + ".", Text: Plain(rest)})
		case strings.HasSuffix(l, ":") && len(l) < 40:
			flush()
			out = append(out, Block{Kind: Label, Text: Plain(l)})
		default:
			para = append(para, l)
		}
	}
	flush()
	if len(code) > 0 { // a fence never closed holds what follows it
		out = append(out, Block{Kind: Code, Text: strings.Join(code, "\n")})
	}
	return out
}

// Plain is s with its emphasis taken out.
func Plain(s string) string { return strings.ReplaceAll(s, "**", "") }

// numbered says whether l is an item of a numbered list: "12. what".
func numbered(l string) bool {
	n, _, ok := strings.Cut(l, ". ")
	if !ok || n == "" || len(n) > 3 {
		return false
	}
	for _, r := range n {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// isRule says whether a table's line is the rule under its header.
func isRule(l string) bool {
	return strings.Trim(l, "|-: ") == "" && strings.Contains(l, "-")
}

// cells are a table row's cells, trimmed, emphasis taken out.
func cells(l string) []string {
	l = strings.TrimSuffix(strings.TrimPrefix(l, "|"), "|")
	parts := strings.Split(l, "|")
	for i, p := range parts {
		parts[i] = Plain(strings.TrimSpace(p))
	}
	return parts
}
