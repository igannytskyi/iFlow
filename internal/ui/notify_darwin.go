package ui

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework AppKit -framework UserNotifications
int iflowInBundle(void);
void iflowNoticesStart(void);
void iflowNotice(const char *title, const char *body, const char *run);
#include <stdlib.h>
*/
import "C"

import (
	"context"
	"sync"
	"unsafe"
)

// The window, run as the app, posts its notifications as itself: a click
// on one brings the window forward at the task it is about. Run bare, the
// program is no app the system knows, and posts as notify does.

var (
	noticesOnce sync.Once
	// noticesOpened is where a notification clicked says which run it was about.
	noticesOpened = make(chan string, 4)
)

// nativeNotices is the window's own way to post, or nil where it runs
// bare, outside an app.
func nativeNotices() func(ctx context.Context, title, body, run string) error {
	if C.iflowInBundle() == 0 {
		return nil
	}
	noticesOnce.Do(func() { C.iflowNoticesStart() })
	return func(_ context.Context, title, body, run string) error {
		t, b, r := C.CString(title), C.CString(body), C.CString(run)
		defer C.free(unsafe.Pointer(t))
		defer C.free(unsafe.Pointer(b))
		defer C.free(unsafe.Pointer(r))
		C.iflowNotice(t, b, r)
		return nil
	}
}

//export iflowNoticeOpened
func iflowNoticeOpened(run *C.char) {
	select {
	case noticesOpened <- C.GoString(run):
	default:
	}
}
