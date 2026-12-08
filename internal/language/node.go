package language

import (
	"path/filepath"
	"slices"
	"strings"
)

// nodeCode is what node needs of code: its check takes one script at a
// time, and none it would have to compile.
func nodeCode(l *Language) {
	l.Check = func(files []string) []string {
		if len(files) != 1 || slices.Contains([]string{".ts", ".tsx", ".jsx"}, strings.ToLower(filepath.Ext(files[0]))) {
			return nil
		}
		return []string{"node", "--check", files[0]}
	}
}
