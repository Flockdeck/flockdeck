package files

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

// The state directory holds the host's keys, token and device list, and a
// project rooted above it contains it. No method returns or changes anything
// in it, for any role (channel.md 6.6). Terminals are not covered.

var protected atomic.Pointer[string]

// Protect sets the directory that is refused.
func Protect(dir string) { protected.Store(&dir) }

var errProtected = api.Errorf(proto.CodeForbidden, "Flockdeck's own state directory cannot be opened here")

// resolve follows every link and junction in path, as far as it exists.
// filepath.EvalSymlinks does not follow junctions.
func resolve(path string) (string, bool) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", false
	}
	for range maxLinkHops {
		vol := filepath.VolumeName(path)
		parts := strings.Split(strings.Trim(path[len(vol):], string(filepath.Separator)), string(filepath.Separator))
		done := vol + string(filepath.Separator)
		again := false
		for i, part := range parts {
			next := filepath.Join(done, part)
			fi, err := os.Lstat(next)
			if err != nil {
				return filepath.Join(append([]string{done}, parts[i:]...)...), true
			}
			// Windows reports a junction as irregular.
			if fi.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
				if to, err := os.Readlink(next); err == nil {
					switch {
					case filepath.IsAbs(to):
					case to != "" && os.IsPathSeparator(to[0]):
						to = vol + to
					default:
						to = filepath.Join(done, to)
					}
					path = filepath.Join(append([]string{to}, parts[i+1:]...)...)
					again = true
					break
				}
			}
			done = next
		}
		if !again {
			return done, true
		}
	}
	return "", false
}

// Protected reports whether path is the state directory or inside it. Files are
// compared, not names, so letter case and short names make no difference.
func Protected(path string) bool {
	dir := protected.Load()
	if dir == nil {
		return false
	}
	state, err := os.Stat(*dir)
	if err != nil {
		return false
	}
	at, ok := resolve(path)
	if !ok {
		return true // too many links to know
	}
	return under(at, state)
}

// holds reports whether the state directory is inside path, which then must not
// be moved or removed.
func holds(path string) bool {
	dir := protected.Load()
	if dir == nil {
		return false
	}
	fi, err := os.Lstat(path)
	// Moving or removing a link leaves what it points at.
	if err != nil || !fi.IsDir() {
		return false
	}
	at, ok := resolve(*dir)
	if !ok {
		return false
	}
	return under(at, fi)
}

// under reports whether at, or a folder above it, is the file dir.
func under(at string, dir os.FileInfo) bool {
	for {
		if fi, err := os.Stat(at); err == nil && os.SameFile(fi, dir) {
			return true
		}
		up := filepath.Dir(at)
		if up == at {
			return false
		}
		at = up
	}
}

// shield is Protected for many paths of one checkout, looking at each folder
// once.
type shield struct {
	root string
	seen map[string]bool
}

func newShield(root string) *shield { return &shield{root: root, seen: map[string]bool{}} }

// hides takes a path relative to the checkout.
func (s *shield) hides(rel string) bool {
	if protected.Load() == nil {
		return false
	}
	full := filepath.Join(s.root, filepath.FromSlash(rel))
	parent := filepath.Dir(full)
	hidden, ok := s.seen[parent]
	if !ok {
		hidden = Protected(parent)
		s.seen[parent] = hidden
	}
	if hidden {
		return true
	}
	// Only a folder or a link can still be, or lead into, the directory.
	fi, err := os.Lstat(full)
	return err == nil && fi.Mode()&(fs.ModeDir|fs.ModeSymlink|fs.ModeIrregular) != 0 && Protected(full)
}

// Shielded returns the test of whether a checkout-relative path is refused.
func Shielded(root string) func(rel string) bool { return newShield(root).hides }

// refuse is errProtected when any of the paths under dir is protected.
func refuse(dir string, paths ...string) error {
	for _, p := range paths {
		if isProtected(filepath.Join(dir, p)) {
			return errProtected
		}
	}
	return nil
}

// isGitName reports whether a directory entry is git's own folder. Windows and
// macOS treat .GIT as .git, so a name that differs only in letter case counts
// there; Linux matches exactly.
func isGitName(name string) bool {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.EqualFold(name, ".git")
	}
	return name == ".git"
}
