// Command idleclaude is a Claude Code that does nothing: it says a version new
// enough to run, and otherwise waits for its input to end, as an idle
// session's claude does. The idle-cost test puts it first on PATH.
package main

import (
	"fmt"
	"io"
	"os"
	"slices"
)

func main() {
	if slices.Contains(os.Args[1:], "--version") {
		fmt.Println("2.1.300 (Claude Code)")
		return
	}
	_, _ = io.Copy(io.Discard, os.Stdin)
}
