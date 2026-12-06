//go:build !windows

package ui

import "os"

// enableColor reports whether stdout is a terminal (Linux/macOS terminals understand ANSI colour).
func EnableColor() bool {
	info, err := os.Stdout.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}
