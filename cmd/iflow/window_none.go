//go:build nowindow

package main

// windowMain has nothing to hold the main thread for: this build has no
// window, and desk says so and ends.
func windowMain() { select {} }
