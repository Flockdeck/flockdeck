package gitx

import (
	"os"
	"time"

	"github.com/jmwri/flockdeck/internal/proctree"
)

// staleAfter is how long an index.lock stays before it can be one a killed
// git left: git holds it for the length of one command, and an agent's are
// brief.
const staleAfter = 10 * time.Second

// gitRunning is whether any git runs on this computer, and whether that could
// be told. A variable so that a test can say.
var gitRunning = func() (running, known bool) { return proctree.Running("git") }

// StaleLock reports whether lock, a repository's index.lock, was left by a git
// that stopped part way: it is there, older than a git command takes, and no
// git runs anywhere on this computer to be holding it. Where that cannot be
// told, it is not taken to be.
func StaleLock(lock string) bool {
	info, err := os.Lstat(lock)
	if err != nil || time.Since(info.ModTime()) < staleAfter {
		return false
	}
	running, known := gitRunning()
	return known && !running
}
