//go:build !darwin

package ui

import "context"

// nativeNotices is nil where the window has no way of its own to post.
func nativeNotices() func(ctx context.Context, title, body, run string) error { return nil }

// noticesOpened is where a notification clicked would say which run it was about.
var noticesOpened = make(chan string)
