#pragma once

#include <stdint.h>
#include <CoreServices/CoreServices.h>

// fswatch is a stream of FSEvents and the queue its callbacks run on.
typedef struct {
	FSEventStreamRef stream;
	dispatch_queue_t queue;
} fswatch;

fswatch *fswatchStart(uintptr_t handle, const char *root);
void fswatchStop(fswatch *w);
