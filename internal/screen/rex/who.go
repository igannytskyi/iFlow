package rex

import (
	"regexp"
	"strings"
)

// The lines a test runner says of a test passed or failed, in the forms
// the common runners print them.
var (
	passes = regexp.MustCompile(`^\s*(ok\s|PASS\b|--- PASS|✓|✔|\d+ passed)`)
	fails  = regexp.MustCompile(`^\s*(FAIL\b|--- FAIL|panic:|✗|✘|\d+ failed|Error:)`)
)

// coloured is one line of the console, in colour.
func coloured(l string) string {
	switch {
	case strings.HasPrefix(l, "$ "):
		return paint(bold+cyan, l)
	case strings.HasPrefix(l, "— passed"):
		return paint(green+bold, l)
	case strings.HasPrefix(l, "— failed"):
		return paint(red+bold, l)
	case strings.HasPrefix(l, "› "):
		return paint(yellow, l)
	case strings.HasPrefix(l, "  ← "), strings.HasPrefix(l, "  in "), strings.HasPrefix(l, "=== RUN"):
		return paint(dim, l)
	case strings.HasPrefix(l, "  ✗ "), fails.MatchString(l):
		return paint(red, l)
	case passes.MatchString(l):
		return paint(green, l)
	}
	return l
}
