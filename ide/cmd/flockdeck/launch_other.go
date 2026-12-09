//go:build !windows

package main

import (
	"os/exec"
	"runtime"

	"github.com/jmwri/flockdeck/internal/sysproc"
)

func openBrowser(url string) error {
	name := "xdg-open"
	if runtime.GOOS == "darwin" {
		name = "open"
	}
	cmd := exec.Command(name, url)
	sysproc.NoWindow(cmd)
	return cmd.Run()
}

func dropOwnConsole() {}
