package ui

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework AppKit
#import <AppKit/AppKit.h>
#include <stdlib.h>

static void iflowSetIcon(const void *png, int n) {
	NSData *data = [NSData dataWithBytes:png length:n];
	dispatch_async(dispatch_get_main_queue(), ^{
		NSImage *image = [[NSImage alloc] initWithData:data];
		if (image != nil) {
			[NSApp setApplicationIconImage:image];
		}
	});
}

static void iflowSetBadge(const char *label) {
	NSString *s = label[0] ? [NSString stringWithUTF8String:label] : nil;
	dispatch_async(dispatch_get_main_queue(), ^{
		[[NSApp dockTile] setBadgeLabel:s];
	});
}
*/
import "C"

import (
	"bytes"
	"image/png"
	"strconv"
	"unsafe"

	"github.com/igannytskyi/iflow/internal/screen/icon"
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

// showBadge puts n on the window's icon in the Dock — how many tasks wait
// for the person — or nothing for none.
func showBadge(n int) {
	label := ""
	if n > 0 {
		label = strconv.Itoa(n)
	}
	cs := C.CString(label)
	defer C.free(unsafe.Pointer(cs))
	C.iflowSetBadge(cs)
}
