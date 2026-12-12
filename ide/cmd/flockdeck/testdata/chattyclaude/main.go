// Command chattyclaude is a Claude Code that writes a line of output every
// CHATTY_EVERY (50ms if unset) until it is ended, as a working session's
// claude does. The host-load test puts it first on PATH.
package main

import (
	"fmt"
	"os"
	"slices"
	"time"
)

func main() {
	if slices.Contains(os.Args[1:], "--version") {
		fmt.Println("2.1.300 (Claude Code)")
		return
	}
	every, err := time.ParseDuration(os.Getenv("CHATTY_EVERY"))
	if err != nil {
		every = 50 * time.Millisecond
	}
	for i := 0; ; i++ {
		fmt.Printf("\x1b[2K\r\x1b[36m* Working\x1b[0m on step %d: reading src/pkg%03d/file%04d.go and writing its tests\r\n", i, i%300, i)
		time.Sleep(every)
	}
}
