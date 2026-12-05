#include <stdint.h>
#include <CoreServices/CoreServices.h>
#include "_cgo_export.h"

static void fswatchCallback(ConstFSEventStreamRef s, void *info, size_t n, void *paths,
                            const FSEventStreamEventFlags flags[], const FSEventStreamEventId ids[]) {
	fswatchEvents((uintptr_t)info, n, (char **)paths, (FSEventStreamEventFlags *)flags);
}

// fswatchStart streams every event under root, each file's own, at once:
// no latency to coalesce them, which the caller does by counting.
FSEventStreamRef fswatchStart(uintptr_t handle, const char *root) {
	CFStringRef path = CFStringCreateWithCString(NULL, root, kCFStringEncodingUTF8);
	if (path == NULL) {
		return NULL;
	}
	CFArrayRef paths = CFArrayCreate(NULL, (const void **)&path, 1, &kCFTypeArrayCallBacks);
	FSEventStreamContext ctx = {0, (void *)handle, NULL, NULL, NULL};
	FSEventStreamRef s = FSEventStreamCreate(NULL, fswatchCallback, &ctx, paths, kFSEventStreamEventIdSinceNow, 0.0,
		kFSEventStreamCreateFlagNoDefer | kFSEventStreamCreateFlagFileEvents | kFSEventStreamCreateFlagWatchRoot);
	CFRelease(paths);
	CFRelease(path);
	if (s == NULL) {
		return NULL;
	}
	FSEventStreamSetDispatchQueue(s, dispatch_queue_create("iflow.fswatch", DISPATCH_QUEUE_SERIAL));
	if (!FSEventStreamStart(s)) {
		FSEventStreamInvalidate(s);
		FSEventStreamRelease(s);
		return NULL;
	}
	return s;
}

void fswatchStop(FSEventStreamRef s) {
	FSEventStreamStop(s);
	FSEventStreamInvalidate(s);
	FSEventStreamRelease(s);
}
