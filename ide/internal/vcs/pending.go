package vcs

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// A worktree is marked as Flockdeck's (madeMark) in the folder git keeps for
// it, which git makes only as it adds the worktree. A host stopped between
// git's add and the mark, by a kill or a power cut, left a worktree that
// Flockdeck took for one made by hand and would not discard. So before git is
// asked, Flockdeck writes down the path it is about to make, pending, in the
// repository's own git folder; once git has made it, the mark is set and the
// record goes. A pending record whose worktree git lists is Flockdeck's, and
// one git does not list is of a worktree never made.

// pendingDir is the folder of pending records in a repository's common git
// folder: one file a worktree, named for its path and holding it.
const pendingDir = "flockdeck-pending"

// pendingRecord is the file that records path as pending in the repository
// whose common git folder is common.
func pendingRecord(common, path string) string {
	sum := sha256.Sum256([]byte(filepath.Clean(path)))
	return filepath.Join(common, pendingDir, hex.EncodeToString(sum[:8]))
}

// markPending records path, a worktree about to be made in the repository at
// root, as pending. A worktree that cannot be recorded is not made.
func markPending(root, path string) error {
	common, err := gitx.CommonDir(root)
	if err != nil {
		return gitFailed(err)
	}
	record := pendingRecord(common, path)
	if err := os.MkdirAll(filepath.Dir(record), 0o700); err != nil {
		return err
	}
	return os.WriteFile(record, []byte(filepath.Clean(path)), 0o600)
}

// dropPending removes the pending record of path in the repository at root,
// after the worktree is marked or was not made after all.
func dropPending(root, path string) {
	if common, err := gitx.CommonDir(root); err == nil {
		_ = os.Remove(pendingRecord(common, path))
	}
}

// madeWhilePending says whether the worktree at path, which git lists, was
// recorded as pending: made by Flockdeck, and stopped before its mark. It is
// then marked, and the record goes.
func madeWhilePending(path string) bool {
	common, ok := gitx.CommonDirAt(path)
	if !ok {
		return false
	}
	for _, p := range pendingPaths(common) {
		if files.SameDir(p.path, path) {
			markMade(path)
			_ = os.Remove(p.record)
			return true
		}
	}
	return false
}

type pending struct{ record, path string }

// pendingPaths lists the pending records in the common git folder common.
func pendingPaths(common string) []pending {
	dir := filepath.Join(common, pendingDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []pending
	for _, e := range entries {
		record := filepath.Join(dir, e.Name())
		if data, err := os.ReadFile(record); err == nil && e.Type().IsRegular() {
			out = append(out, pending{record, string(data)})
		}
	}
	return out
}

// SettlePending, at the host's start, settles the worktrees recorded as
// pending in the repository of the checkout at dir: each git lists is marked
// as Flockdeck's, and the record of each it does not is dropped.
func SettlePending(dir string) error {
	common, err := gitx.CommonDir(dir)
	if err != nil {
		return gitFailed(err)
	}
	records := pendingPaths(common)
	if len(records) == 0 {
		return nil
	}
	listed, err := gitx.List(dir)
	if err != nil {
		return gitFailed(err)
	}
	var errs []error
	for _, p := range records {
		for _, w := range listed {
			if !w.Main && files.SameDir(w.Path, p.path) {
				markMade(w.Path)
				break
			}
		}
		if err := os.Remove(p.record); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
