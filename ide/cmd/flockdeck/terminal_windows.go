package main

import (
	"os"

	"golang.org/x/sys/windows"
)

// terminalFile reports whether f is a console.
func terminalFile(f *os.File) bool {
	var mode uint32
	return windows.GetConsoleMode(windows.Handle(f.Fd()), &mode) == nil
}
