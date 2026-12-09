package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"

	"github.com/jmwri/flockdeck/internal/sysproc"
)

func openBrowser(url string) error {
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	cmd := exec.Command(filepath.Join(root, "System32", "rundll32.exe"), "url.dll,FileProtocolHandler", url)
	sysproc.NoWindow(cmd)
	return cmd.Run()
}

// dropOwnConsole closes the console window when this process is the only one
// using it, which is what a double-clicked shortcut or the old app's relaunch
// gives. Started from a terminal the console is shared and stays. The window
// can show for a moment before this runs: the program is a console program
// so that serve and the commands print, and a program of the other kind
// would need a console twin for every command.
func dropOwnConsole() {
	k := syscall.NewLazyDLL("kernel32.dll")
	var pids [2]uint32
	n, _, _ := k.NewProc("GetConsoleProcessList").Call(uintptr(unsafe.Pointer(&pids[0])), uintptr(len(pids)))
	if n == 1 {
		k.NewProc("FreeConsole").Call()
	}
}
