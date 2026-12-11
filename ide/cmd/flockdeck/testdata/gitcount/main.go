// Command gitcount runs the git that GITCOUNT_REAL names with its own
// arguments, and adds a line to GITCOUNT_LOG: the git command, and the CPU
// milliseconds it took. The idle-cost test puts it first on PATH as git.
package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

func main() {
	cmd := exec.Command(os.Getenv("GITCOUNT_REAL"), os.Args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	err := cmd.Run()
	code := 0
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		code = exit.ExitCode()
	case err != nil:
		fmt.Fprintln(os.Stderr, "gitcount:", err)
		os.Exit(127)
	}
	cpu := cmd.ProcessState.UserTime() + cmd.ProcessState.SystemTime()
	if f, err := os.OpenFile(os.Getenv("GITCOUNT_LOG"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		fmt.Fprintf(f, "%s %d\n", command(os.Args[1:]), cpu.Milliseconds())
		f.Close()
	}
	os.Exit(code)
}

// command is the git command among git's own options: "status", "ls-files".
func command(args []string) string {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-c" || a == "-C":
			i++
		case strings.HasPrefix(a, "-"):
		default:
			return a
		}
	}
	return "?"
}
