package main

import (
	"os"

	"golang.org/x/sys/unix"
)

// terminalFile reports whether f is a terminal.
func terminalFile(f *os.File) bool {
	_, err := unix.IoctlGetTermios(int(f.Fd()), unix.TCGETS)
	return err == nil
}
