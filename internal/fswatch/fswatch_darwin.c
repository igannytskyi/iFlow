#include <stdint.h>
#include <stdlib.h>
#include <CoreServices/CoreServices.h>
#include "_cgo_export.h"
#include "fswatch_darwin.h"

static void fswatchCallback(ConstFSEventStreamRef s, void *info, size_t n, void *paths,
                            const FSEventStreamEventFlags flags[], const FSEventStreamEventId ids[]) {
	fswatchEvents((uintptr_t)info, n, (char **)paths, (FSEventStreamEventFlags *)flags);
}

// fswatchStart streams every event under root, each file's own, at once:
// no latency to coalesce them, which the caller does by counting.
fswatch *fswatchStart(uintptr_t handle, const char *root) {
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
	dispatch_queue_t q = dispatch_queue_create("iflow.fswatch", DISPATCH_QUEUE_SERIAL);
	FSEventStreamSetDispatchQueue(s, q);
	if (!FSEventStreamStart(s)) {
		FSEventStreamInvalidate(s);
		FSEventStreamRelease(s);
		dispatch_release(q);
		return NULL;
	}
	fswatch *w = malloc(sizeof *w);
	w->stream = s;
	w->queue = q;
	return w;
}

static void nothing(void *ctx) {}

// fswatchStop stops the stream and returns once no callback of it runs or
// is still to run: invalidating a stream stops new ones being queued, and
// a block run through its serial queue after that runs after every one
// queued before.
void fswatchStop(fswatch *w) {
	FSEventStreamStop(w->stream);
	FSEventStreamInvalidate(w->stream);
	dispatch_sync_f(w->queue, NULL, nothing);
	FSEventStreamRelease(w->stream);
	dispatch_release(w->queue);
	free(w);
}
