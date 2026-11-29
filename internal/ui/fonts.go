package ui

import (
	"os"
	"sync"

	"gioui.org/font"
	"gioui.org/font/gofont"
	"gioui.org/font/opentype"
)

// The window sets its words in the faces of the system it runs on, as a
// native terminal of panes does: on a Mac, Helvetica Neue for what it says
// and Menlo for code, read from the system's own font folder, never shipped
// with the program. Where they are not there, the Go faces stand in.

// sansFace and monoFace are the typefaces asked for, each falling back to
// the Go face of its kind.
const (
	sansFace font.Typeface = "Helvetica Neue, Go"
	monoFace font.Typeface = "Menlo, Go Mono"
)

// systemFaces are the faces the system has of the families above.
var systemFaces = sync.OnceValue(func() []font.FontFace {
	faces := gofont.Collection()
	for _, path := range []string{"/System/Library/Fonts/HelveticaNeue.ttc", "/System/Library/Fonts/Menlo.ttc"} {
		b, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if fs, err := opentype.ParseCollection(b); err == nil {
			faces = append(faces, fs...)
		}
	}
	return faces
})
