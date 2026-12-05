package fswatch

/*
#cgo LDFLAGS: -framework CoreServices
#include <stdint.h>
#include <stdlib.h>
#include <CoreServices/CoreServices.h>

FSEventStreamRef fswatchStart(uintptr_t handle, const char *root);
void fswatchStop(FSEventStreamRef s);
*/
import "C"

import (
	"runtime/cgo"
	"unsafe"
)

// stream is the FSEvents stream of a Watcher, and the handle by which its
// callback finds it.
type stream struct {
	ref    C.FSEventStreamRef
	handle cgo.Handle
}

func (w *Watcher) start() error {
	w.stream.handle = cgo.NewHandle(w)
	root := C.CString(w.root)
	defer C.free(unsafe.Pointer(root))
	w.stream.ref = C.fswatchStart(C.uintptr_t(w.stream.handle), root)
	if w.stream.ref == nil {
		w.stream.handle.Delete()
		return ErrUnwatched
	}
	return nil
}

func (w *Watcher) stop() {
	if w.stream.ref != nil {
		C.fswatchStop(w.stream.ref) // waits out a callback under way
		w.stream.ref = nil
		w.stream.handle.Delete()
	}
}

// The flags of an event that say the stream lost track: events were
// dropped, or the root itself moved.
const untrusted = C.kFSEventStreamEventFlagMustScanSubDirs | C.kFSEventStreamEventFlagUserDropped |
	C.kFSEventStreamEventFlagKernelDropped | C.kFSEventStreamEventFlagRootChanged

//export fswatchEvents
func fswatchEvents(handle C.uintptr_t, n C.size_t, paths **C.char, flags *C.FSEventStreamEventFlags) {
	w := cgo.Handle(handle).Value().(*Watcher)
	ps, fs := unsafe.Slice(paths, int(n)), unsafe.Slice(flags, int(n))
	for i := range ps {
		if fs[i]&untrusted != 0 || w.kept(C.GoString(ps[i])) {
			w.changed() // once for the batch: what moved is for the caller to look at
			return
		}
	}
}
