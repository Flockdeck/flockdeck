package files

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

// browseLimit is the most folders one listing names.
const browseLimit = 2000

// Browse lists the folders in path, for choosing one to open as a project
// from a device with no folder dialog of its own. An empty path is the home
// folder. Files are left out, and so is the state directory, which project
// open refuses; browsing into it is refused the same way.
func Browse(path string) (proto.BrowseResult, error) {
	var res proto.BrowseResult
	dir := userPath(path)
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return res, api.Errorf(proto.CodeUnavailable, "this machine has no home folder; type a full path")
		}
		dir = filepath.Clean(home)
	}
	if !filepath.IsAbs(dir) {
		return res, api.Errorf(proto.CodeInvalid, "give the folder's full path")
	}
	if Protected(dir) {
		return res, errProtected
	}
	entries, err := os.ReadDir(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return res, api.Errorf(proto.CodeNotFound, "there is no folder at that path")
	case err != nil:
		return res, api.Errorf(proto.CodeInvalid, "that folder cannot be read")
	}
	res.Path, res.Folders = dir, []string{}
	if parent := filepath.Dir(dir); parent != dir {
		res.Parent = parent
	}
	for _, e := range entries {
		if !isFolder(dir, e) || Protected(filepath.Join(dir, e.Name())) {
			continue
		}
		if len(res.Folders) == browseLimit {
			res.Truncated = true
			break
		}
		res.Folders = append(res.Folders, e.Name())
	}
	slices.SortFunc(res.Folders, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	return res, nil
}

// isFolder reports whether the entry is a folder, or a link to one.
func isFolder(dir string, e fs.DirEntry) bool {
	if e.IsDir() {
		return true
	}
	if e.Type()&fs.ModeSymlink == 0 {
		return false
	}
	fi, err := os.Stat(filepath.Join(dir, e.Name()))
	return err == nil && fi.IsDir()
}
