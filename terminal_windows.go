package main

import (
	"os"
	"syscall"
)

// enableColour turns on escape codes, which the classic Windows console
// leaves off by default. It reports whether out can show them.
func enableColour(out *os.File) bool {
	const enableVirtualTerminal = 0x4
	handle := syscall.Handle(out.Fd())
	var mode uint32
	if syscall.GetConsoleMode(handle, &mode) != nil {
		return false // not a console
	}
	set := syscall.NewLazyDLL("kernel32.dll").NewProc("SetConsoleMode")
	ok, _, _ := set.Call(uintptr(handle), uintptr(mode|enableVirtualTerminal))
	return ok != 0
}
