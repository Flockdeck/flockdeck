// Package fakestart caps how often a fake server built by a provider test
// may start. A fake that its program under test restarts in a loop would
// otherwise start without end; each start claims a file in a folder the
// test gives, and once Max are claimed the fake refuses to run.
package fakestart

import (
	"fmt"
	"os"
	"path/filepath"
)

// Max is how many times a fake may start in one folder.
const Max = 50

// Claim takes the next free start file in dir, and reports false once Max
// are taken.
func Claim(dir string) bool {
	for i := 0; i < Max; i++ {
		f, err := os.OpenFile(filepath.Join(dir, fmt.Sprintf("start-%d", i)), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			f.Close()
			return true
		}
	}
	return false
}
