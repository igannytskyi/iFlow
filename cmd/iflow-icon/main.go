// Command iflow-icon draws the workbench's icon: three stages of a change
// rising from left to right on an indigo square, the last one landed. It
// writes a 1024-pixel PNG, from which the macOS icon set is made:
//
//	go run ./cmd/iflow-icon icon.png
//	mkdir iFlow.iconset && for s in 16 32 128 256 512; do
//	  sips -z $s $s icon.png --out iFlow.iconset/icon_${s}x${s}.png
//	  sips -z $((s*2)) $((s*2)) icon.png --out iFlow.iconset/icon_${s}x${s}@2x.png
//	done && iconutil -c icns iFlow.iconset
package main

import (
	"fmt"
	"image/png"
	"os"

	"github.com/igannytskyi/iflow/internal/screen/icon"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: iflow-icon <out.png>")
		os.Exit(2)
	}
	f, err := os.Create(os.Args[1])
	if err == nil {
		err = png.Encode(f, icon.Draw())
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
