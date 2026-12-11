package vcs

import (
	"encoding/base64"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jmwri/flockdeck/ide/internal/id"
	"github.com/jmwri/flockdeck/ide/internal/statefile"
	"github.com/jmwri/flockdeck/ide/proto"
)

// maxShelves is the most shelves listed for one repository.
const maxShelves = 200

// ShelfFiles keeps shelves as files under a folder of the host's state
// directory: shelf/<project id>/<repository>/<shelf id>.json, the repository
// named so that no path of it can climb out.
type ShelfFiles struct{ dir string }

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
		name = "r-" + base64.RawURLEncoding.EncodeToString([]byte(repo))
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
		shelf, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || !e.Type().IsRegular() {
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
	return gitFailed(statefile.Save(path, shelf))
}

func (s *ShelfFiles) Drop(project, repo, shelf string) error {
	path, err := s.file(project, repo, shelf)
	if err != nil {
		return err
	}
	if err := os.Remove(path); errors.Is(err, fs.ErrNotExist) {
		return coded(proto.CodeNotFound, "that shelf is not there any more")
	} else if err != nil {
		return gitFailed(err)
	}
	return nil
}

// Forget removes every shelf of a project that is no longer kept.
func (s *ShelfFiles) Forget(project string) {
	if id.Valid(project) {
		_ = os.RemoveAll(filepath.Join(s.dir, project))
	}
}
