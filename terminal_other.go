//go:build !windows

package main

import "os"

// enableColour reports whether out can show escape codes.
func enableColour(out *os.File) bool {
	info, err := out.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0 && os.Getenv("TERM") != "dumb"
}
