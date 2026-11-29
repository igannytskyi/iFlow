package ui

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework AppKit
#import <AppKit/AppKit.h>

static void iflowSetIcon(const void *png, int n) {
	NSData *data = [NSData dataWithBytes:png length:n];
	dispatch_async(dispatch_get_main_queue(), ^{
		NSImage *image = [[NSImage alloc] initWithData:data];
		if (image != nil) {
			[NSApp setApplicationIconImage:image];
		}
	});
}
*/
import "C"

import (
	"bytes"
	"image/png"
	"unsafe"

	"github.com/igannytskyi/iflow/internal/icon"
)

// showIcon gives the running window the workbench's icon in the Dock and
// the app switcher. An app bundle names its icon itself; the program
// started bare — bin/iflow desk — has none of its own, and macOS would
// show a terminal program's.
func showIcon() {
	var b bytes.Buffer
	if err := png.Encode(&b, icon.Draw()); err != nil {
		return
	}
	C.iflowSetIcon(unsafe.Pointer(&b.Bytes()[0]), C.int(b.Len()))
}
