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

// Protect sets the directory that is refused. Its scratch folder, which
// holds the user's scratch files, is not.
func Protect(dir string) { protected.Store(&dir) }

var errProtected = api.Errorf(proto.CodeForbidden, "Flockdeck's own state folder cannot be opened here")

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
	if !under(at, state) {
		return false
	}
	scratch, ok := scratchFolderInfo()
	return !ok || !under(at, scratch)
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

// A hard link gives a file of the state directory a second name, inside a
// checkout, that no check of paths sees: it is a plain file there. So what is
// opened to be read is refused when it is one of the state directory's files.
// Only a file with more than one name is compared.

// isStateFile reports whether f, opened to be read, is a file of the state
// directory.
func isStateFile(f *os.File) bool {
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		return false
	}
	if n, err := Links(f); err == nil && n < 2 {
		return false
	}
	return amongStateFiles(fi)
}

// LinksToState reports whether the file at path is a file of the state
// directory under another name. Anything that is not a plain file is not.
func LinksToState(path string) bool {
	if fi, err := os.Lstat(path); err != nil || !fi.Mode().IsRegular() {
		return false
	}
	f, err := os.OpenFile(path, os.O_RDONLY|openNoWait, 0)
	if err != nil {
		return false
	}
	defer f.Close()
	return isStateFile(f)
}

// amongStateFiles reports whether fi is a file at the top of the state
// directory or in a folder of it, which is where its keys, token, device list
// and identity are. The scratch folder holds the user's own files.
func amongStateFiles(fi os.FileInfo) bool {
	dir := protected.Load()
	if dir == nil {
		return false
	}
	scratch, _ := scratchFolderInfo()
	top, _ := os.ReadDir(*dir)
	for _, e := range top {
		at := filepath.Join(*dir, e.Name())
		if e.Type().IsRegular() {
			if other, err := os.Stat(at); err == nil && os.SameFile(fi, other) {
				return true
			}
			continue
		}
		if !e.IsDir() {
			continue
		}
		if here, err := os.Stat(at); err != nil || (scratch != nil && os.SameFile(here, scratch)) {
			continue
		}
		inner, _ := os.ReadDir(at)
		for _, f := range inner {
			if !f.Type().IsRegular() {
				continue
			}
			if other, err := os.Stat(filepath.Join(at, f.Name())); err == nil && os.SameFile(fi, other) {
				return true
			}
		}
	}
	return false
}

// shield is Protected for many paths of one checkout, looking at each folder
// once. A listing asks about thousands of files, and an Lstat of each took
// 2.5 s for 20,000 on Windows, so a folder asked about twice is read whole,
// once, for which of its entries are folders or links. A plain folder inside
// the checkout is hidden when the folder above it is, or when it is the state
// directory itself: resolving its whole path again for each of 400 folders
// took most of another second.
type shield struct {
	root string
	// state is the state directory, once looked up.
	state     os.FileInfo
	stateRead bool
	// seen holds whether a folder is hidden.
	seen map[string]bool
	// leads holds, for a folder read whole, the kinds of its entries that
	// are folders or links, by folded name.
	leads map[string]map[string]fs.FileMode
	// asked counts the entries of a folder not yet read whole.
	asked map[string]int
	// inside says whether the state directory is in the checkout at all,
	// once looked up: when it is not, no plain folder there is it.
	inside, insideRead bool
}

func newShield(root string) *shield {
	return &shield{root: root, seen: map[string]bool{}, leads: map[string]map[string]fs.FileMode{}, asked: map[string]int{}}
}

// hides takes a path relative to the checkout.
func (s *shield) hides(rel string) bool {
	if protected.Load() == nil {
		return false
	}
	full := filepath.Join(s.root, filepath.FromSlash(rel))
	parent := filepath.Dir(full)
	if s.folderHidden(parent) {
		return true
	}
	// Only a folder or a link can still be, or lead into, the directory. A
	// plain folder under one that is not hidden is hidden only when it is the
	// state directory: resolving the whole path of each of a listing's 1,000
	// folders took 4.7 s on Windows.
	switch mode := s.leadsOn(parent, full); {
	case mode == 0:
		return false
	case mode.IsDir():
		return s.stateInside() && s.isState(full)
	default:
		return isProtected(full)
	}
}

// stateInside says whether the state directory is the checkout or in it.
// A plain folder of the checkout is a folder of the checkout's real path,
// so it can be the state directory only when the state directory's real
// path is under that.
func (s *shield) stateInside() bool {
	if !s.insideRead {
		s.insideRead = true
		dir := protected.Load()
		root, err := os.Stat(s.root)
		at, ok := "", false
		if dir != nil {
			at, ok = resolve(*dir)
		}
		// Not knowing is taken as inside, which asks about each folder.
		s.inside = err != nil || !ok || under(at, root)
	}
	return s.inside
}

// folderHidden is Protected for a folder of the checkout, or above it.
func (s *shield) folderHidden(dir string) bool {
	if hidden, ok := s.seen[dir]; ok {
		return hidden
	}
	hidden := false
	up := filepath.Dir(dir)
	fi, err := os.Lstat(dir)
	switch {
	case up == dir || !s.holds(up) || err != nil || !fi.Mode().IsDir():
		// Above the checkout, gone, or a link: its whole path is resolved.
		hidden = isProtected(dir)
	default:
		hidden = s.folderHidden(up) || s.isState(dir)
	}
	s.seen[dir] = hidden
	return hidden
}

// holds says whether dir is the checkout or a folder in it, by name.
func (s *shield) holds(dir string) bool {
	rel, err := filepath.Rel(s.root, dir)
	return err == nil && (rel == "." || filepath.IsLocal(rel))
}

// isState says whether dir is the state directory.
func (s *shield) isState(dir string) bool {
	if !s.stateRead {
		s.stateRead = true
		if at := protected.Load(); at != nil {
			s.state, _ = os.Stat(*at)
		}
	}
	fi, err := os.Stat(dir)
	return s.state != nil && err == nil && os.SameFile(fi, s.state)
}

// leadsOn is the kind of full, an entry of parent, when it is a folder or a
// link, and 0 when it is neither.
func (s *shield) leadsOn(parent, full string) fs.FileMode {
	leads, read := s.leads[parent]
	if !read && s.asked[parent] > 0 {
		leads, read = folderLeads(parent), true
		s.leads[parent] = leads
		delete(s.asked, parent)
	}
	if read {
		return leads[foldName(filepath.Base(full))]
	}
	s.asked[parent]++
	fi, err := os.Lstat(full)
	if err != nil {
		return 0
	}
	return leadsOut(fi.Mode())
}

// folderLeads is the kinds of the entries of dir that are folders or links,
// by folded name.
func folderLeads(dir string) map[string]fs.FileMode {
	list, _ := os.ReadDir(dir)
	out := map[string]fs.FileMode{}
	for _, d := range list {
		if m := leadsOut(d.Type()); m != 0 {
			out[foldName(d.Name())] = m
		}
	}
	return out
}

// leadsOut is the part of m that makes it a folder or a link: a link that
// is also a folder, as a Windows junction can be, counts as a link.
func leadsOut(m fs.FileMode) fs.FileMode {
	if k := m & (fs.ModeSymlink | fs.ModeIrregular); k != 0 {
		return k
	}
	return m & fs.ModeDir
}

// foldName is a name as this system compares it: Windows and macOS treat
// names that differ only in letter case as one.
func foldName(name string) string {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.ToLower(name)
	}
	return name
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
