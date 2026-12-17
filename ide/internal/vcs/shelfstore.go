package vcs

import (
	"encoding/base32"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jmwri/flockdeck/ide/internal/id"
	"github.com/jmwri/flockdeck/ide/internal/statefile"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/heldfile"
)

// maxShelves is the most shelves one repository keeps.
const maxShelves = 200

// shelfID is the shelf a folder entry holds, if it is one.
func shelfID(e fs.DirEntry) (string, bool) {
	shelf, ok := strings.CutSuffix(e.Name(), ".json")
	return shelf, ok && e.Type().IsRegular()
}

// shelfCount is how many of entries are shelves.
func shelfCount(entries []fs.DirEntry) int {
	n := 0
	for _, e := range entries {
		if _, ok := shelfID(e); ok {
			n++
		}
	}
	return n
}

// ShelfFiles keeps shelves as files under a folder of the host's state
// directory: shelf/<project id>/<repository>/<shelf id>.json, the repository
// named so that no path of it can climb out, in letters of one case, so that
// two repositories never share a folder where case is ignored.
type ShelfFiles struct{ dir string }

// repoFolder spells a repository's path as a folder name.
var repoFolder = base32.NewEncoding("abcdefghijklmnopqrstuvwxyz234567").WithPadding(base32.NoPadding)

// OpenShelves keeps shelves in the shelf folder of the state directory.
func OpenShelves(stateDir string) *ShelfFiles {
	return &ShelfFiles{dir: filepath.Join(stateDir, "shelf")}
}

// folder is where a repository's shelves are.
func (s *ShelfFiles) folder(project, repo string) (string, error) {
	if !id.Valid(project) {
		return "", coded(proto.CodeInvalid, "that is not a project id")
	}
	name := "_"
	if repo != "" {
		name = "r-" + repoFolder.EncodeToString([]byte(repo))
	}
	return filepath.Join(s.dir, project, name), nil
}

// file is where one shelf is.
func (s *ShelfFiles) file(project, repo, shelf string) (string, error) {
	dir, err := s.folder(project, repo)
	if err != nil {
		return "", err
	}
	if !id.Valid(shelf) {
		return "", coded(proto.CodeNotFound, "that shelf is not there any more")
	}
	return filepath.Join(dir, shelf+".json"), nil
}

func (s *ShelfFiles) List(project, repo string) ([]proto.Shelf, error) {
	dir, err := s.folder(project, repo)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return []proto.Shelf{}, nil
	}
	if err != nil {
		return nil, gitFailed(err)
	}
	list := []proto.Shelf{}
	for _, e := range entries {
		shelf, ok := shelfID(e)
		if !ok {
			continue
		}
		// One that cannot be read is left out, not the whole list.
		if got, err := s.Get(project, repo, shelf); err == nil {
			list = append(list, got.Shelf)
		}
	}
	slices.SortFunc(list, func(a, b proto.Shelf) int { return strings.Compare(b.Date, a.Date) })
	return list[:min(len(list), maxShelves)], nil
}

func (s *ShelfFiles) Get(project, repo, shelf string) (Shelved, error) {
	var got Shelved
	path, err := s.file(project, repo, shelf)
	if err != nil {
		return got, err
	}
	found, err := statefile.Load(path, &got)
	if err == nil && (!found || got.ID != shelf) {
		err = coded(proto.CodeNotFound, "that shelf is not there any more")
	}
	return got, err
}

func (s *ShelfFiles) Put(project, repo string, shelf Shelved) error {
	path, err := s.file(project, repo, shelf.ID)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return gitFailed(err)
	}
	// One past the most listed could be neither seen nor dropped, and kept
	// for good.
	if entries, err := os.ReadDir(filepath.Dir(path)); err == nil && shelfCount(entries) >= maxShelves {
		if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
			return coded(proto.CodeConflict, fmt.Sprintf("this repository has %d shelves; drop some before shelving more", maxShelves))
		}
	}
	return gitFailed(statefile.Save(path, shelf))
}

func (s *ShelfFiles) Drop(project, repo, shelf string) error {
	path, err := s.file(project, repo, shelf)
	if err != nil {
		return err
	}
	// Windows refuses while a scanner or indexer has the file open.
	if err := heldfile.Retry(func() error { return os.Remove(path) }); errors.Is(err, fs.ErrNotExist) {
		return coded(proto.CodeNotFound, "that shelf is not there any more")
	} else if err != nil {
		return gitFailed(err)
	}
	return nil
}

// Repos is the repositories of a project that have shelves, as the store
// was given them.
func (s *ShelfFiles) Repos(project string) ([]string, error) {
	if !id.Valid(project) {
		return nil, coded(proto.CodeInvalid, "that is not a project id")
	}
	entries, err := os.ReadDir(filepath.Join(s.dir, project))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, gitFailed(err)
	}
	var repos []string
	for _, e := range entries {
		if e.Name() == "_" {
			repos = append(repos, "")
		} else if enc, ok := strings.CutPrefix(e.Name(), "r-"); ok {
			if repo, err := repoFolder.DecodeString(enc); err == nil {
				repos = append(repos, string(repo))
			}
		}
	}
	return repos, nil
}

// Move gives the shelves of repository from of a project to repository to.
func (s *ShelfFiles) Move(project, from, to string) error {
	src, err := s.folder(project, from)
	if err != nil {
		return err
	}
	dst, err := s.folder(project, to)
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return gitFailed(err)
	}
	if err := os.MkdirAll(dst, 0o700); err != nil {
		return gitFailed(err)
	}
	for _, e := range entries {
		if err := os.Rename(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())); err != nil {
			return gitFailed(err)
		}
	}
	return gitFailed(os.Remove(src))
}

// Forget removes every shelf of a project that is no longer kept.
func (s *ShelfFiles) Forget(project string) {
	if id.Valid(project) {
		_ = os.RemoveAll(filepath.Join(s.dir, project))
	}
}
