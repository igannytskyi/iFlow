//go:build !darwin

package ui

// showIcon does nothing where the window's icon is the desktop's to give.
func showIcon() {}
