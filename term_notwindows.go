//go:build !windows

package main

import "os"

// enableColor reports whether stdout is a terminal (Linux/macOS terminals understand ANSI colour).
func enableColor() bool {
	// Redirected output should remain plain so escape sequences do not pollute files.
	info, err := os.Stdout.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}
