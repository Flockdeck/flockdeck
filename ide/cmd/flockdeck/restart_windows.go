package main

import (
	"io"
	"os"
	"os/exec"
)

// startAgain starts the program as it now is on disk, in the same console, and
// leaves it running when this process ends.
func startAgain(exe string, args []string, stdout, stderr io.Writer) error {
	cmd := exec.Command(exe, args...)
	cmd.Env = os.Environ()
	cmd.Stdout, cmd.Stderr = stdout, stderr
	return cmd.Start()
}
