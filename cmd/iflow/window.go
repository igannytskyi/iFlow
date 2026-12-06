//go:build !nowindow

package main

import "github.com/igannytskyi/iflow/internal/screen/ui"

// windowMain gives the main thread to the window, which some platforms need.
func windowMain() { ui.Main() }
