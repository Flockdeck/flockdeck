package gitx

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// The folders gitx makes in the temporary folder: a radar scratch store or a
// three-way apply's index (scratchPrefix), and the copied index of a commit
// of what is staged (indexPrefix). Each is removed when its work ends, but a
// host stopped part way, by a crash or a power cut, leaves it, with copies of
// a repository's index and blobs of its files. SweepTemp removes those.
const indexPrefix = "flockdeck-index-"

var tempPrefixes = []string{scratchPrefix, indexPrefix}

// tempRoot is where the folders are made. A variable so that a test can say.
var tempRoot = os.TempDir

var (
	liveMu sync.Mutex
	live   = map[string]bool{}
)

// makeTemp makes a folder of prefix in the temporary folder, kept from
// SweepTemp until dropTemp.
func makeTemp(prefix string) (string, error) {
	dir, err := os.MkdirTemp(tempRoot(), prefix)
	if err != nil {
		return "", err
	}
	liveMu.Lock()
	live[dir] = true
	liveMu.Unlock()
	return dir, nil
}

// dropTemp removes a folder makeTemp made.
func dropTemp(dir string) error {
	liveMu.Lock()
	delete(live, dir)
	liveMu.Unlock()
	return os.RemoveAll(dir)
}

// SweepTemp removes the folders gitx made in the temporary folder that no
// work has touched for age, and that are not this process's own. Another
// host using the same temporary folder writes into its folders as it works,
// so one in use is newer than age. It returns how many it removed.
func SweepTemp(age time.Duration) int {
	root := tempRoot()
	entries, err := os.ReadDir(root)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		if !e.IsDir() || !hasTempPrefix(e.Name()) {
			continue
		}
		dir := filepath.Join(root, e.Name())
		liveMu.Lock()
		ours := live[dir]
		liveMu.Unlock()
		if ours || touchedWithin(dir, age) {
			continue
		}
		if os.RemoveAll(dir) == nil {
			n++
		}
	}
	return n
}

func hasTempPrefix(name string) bool {
	for _, p := range tempPrefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// touchedWithin says whether dir, or anything directly in it, changed within
// age, or whether that could not be told.
func touchedWithin(dir string, age time.Duration) bool {
	since := time.Now().Add(-age)
	info, err := os.Lstat(dir)
	if err != nil || info.ModTime().After(since) {
		return true
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return true
	}
	for _, e := range entries {
		fi, err := e.Info()
		if err != nil || fi.ModTime().After(since) {
			return true
		}
	}
	return false
}
