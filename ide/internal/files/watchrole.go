package files

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

// A Watch device reads nothing inside .git: its config and hooks can hold
// credentials that the working tree does not show.

// InGit reports whether rel under dir is git's own folder or file, or inside
// it, however it is reached. Links are followed, and files are compared as well
// as names, so a short name makes no difference.
func InGit(dir, rel string) bool {
	at, ok := resolve(filepath.Join(dir, filepath.FromSlash(rel)))
	if !ok {
		return true // too many links to know
	}
	for {
		up := filepath.Dir(at)
		if up == at {
			return false
		}
		if strings.EqualFold(strings.TrimRight(filepath.Base(at), ". "), ".git") {
			return true
		}
		if fi, err := os.Stat(at); err == nil {
			if git, err := os.Stat(filepath.Join(up, ".git")); err == nil && os.SameFile(fi, git) {
				return true
			}
		}
		at = up
	}
}

// MayRead refuses a device that can only watch a read inside .git or the
// scratch folder.
func MayRead(c *api.Conn, dir, rel string) error {
	if c.Role() == proto.RoleOwner {
		return nil
	}
	if InGit(dir, rel) {
		return api.Errorf(proto.CodeForbidden, "this device can only watch, and cannot read inside .git")
	}
	if inScratch(filepath.Join(dir, filepath.FromSlash(rel))) {
		return errScratchWatch
	}
	return nil
}

// watchSkips is what Names and Search leave out for c.
func watchSkips(c *api.Conn, dir string) []func(string) bool {
	if c.Role() == proto.RoleOwner {
		return nil
	}
	return []func(string) bool{gitFilter(dir), scratchFilter(dir)}
}

// scratchFilter is inScratch for many paths of one checkout, each folder
// resolved once: a file is in the scratch folder by its folder, or as a link.
// Not safe for use by more than one goroutine.
func scratchFilter(dir string) func(rel string) bool {
	if _, ok := scratchFolderInfo(); !ok {
		return func(string) bool { return false }
	}
	folders := map[string]bool{}
	return func(rel string) bool {
		up := path.Dir(rel)
		in, ok := folders[up]
		if !ok {
			in = inScratch(filepath.Join(dir, filepath.FromSlash(up)))
			folders[up] = in
		}
		if in {
			return true
		}
		full := filepath.Join(dir, filepath.FromSlash(rel))
		fi, err := os.Lstat(full)
		return err == nil && fi.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 && inScratch(full)
	}
}

// inGit is InGit, counted by a test.
var inGit = InGit

// gitFilter is InGit for many paths of one checkout, as Names and Search ask
// it. Each folder is resolved once: a file in a folder outside git is in git
// only by its own name, as a link, or as another name for the folder's .git.
// Not safe for use by more than one goroutine.
func gitFilter(dir string) func(rel string) bool {
	type folder struct {
		in  bool
		git os.FileInfo // its .git, or nil
	}
	folders := map[string]folder{}
	return func(rel string) bool {
		up, name := path.Split(rel)
		up = path.Clean("./" + up)
		f, ok := folders[up]
		if !ok {
			f.in = inGit(dir, up)
			if !f.in {
				f.git, _ = os.Stat(filepath.Join(dir, filepath.FromSlash(up), ".git"))
			}
			folders[up] = f
		}
		if f.in {
			return true
		}
		fi, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil || fi.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 || strings.EqualFold(strings.TrimRight(name, ". "), ".git") {
			return inGit(dir, rel)
		}
		return f.git != nil && os.SameFile(fi, f.git)
	}
}
