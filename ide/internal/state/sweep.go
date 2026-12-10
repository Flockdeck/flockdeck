package state

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// tempFile is the name store.WriteAtomic gives the file it writes before the
// rename: the file's own name, ".tmp", and a number.
var tempFile = regexp.MustCompile(`\.tmp[0-9]+$`)

// tempDir is the folder secure.EnsureHostIdentity makes the keys in.
const tempDir = "identity.tmp-"

// SweepTemps removes what writes cut short by a crash or a power cut left in
// the state directory and the folders in it: temporaries of store.WriteAtomic,
// which can hold API keys and the relay credential, and a half-made identity
// folder. Only those older than age go, so that nothing being written now is
// taken. It is called with the host lock held, and returns how many went.
func SweepTemps(dir string, age time.Duration) int {
	cutoff := time.Now().Add(-age)
	removed := 0
	old := func(e os.DirEntry) bool {
		fi, err := e.Info()
		return err == nil && fi.ModTime().Before(cutoff)
	}
	var sweep func(dir string, depth int)
	sweep = func(dir string, depth int) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, e := range entries {
			path := filepath.Join(dir, e.Name())
			switch {
			case e.Type()&os.ModeSymlink != 0:
			case e.IsDir() && depth == 0 && strings.HasPrefix(e.Name(), tempDir):
				if old(e) && os.RemoveAll(path) == nil {
					removed++
				}
			case e.IsDir():
				if depth == 0 {
					sweep(path, depth+1)
				}
			case e.Type().IsRegular() && tempFile.MatchString(e.Name()):
				if old(e) && os.Remove(path) == nil {
					removed++
				}
			}
		}
	}
	sweep(dir, 0)
	return removed
}
