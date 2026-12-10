package selfupdate

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Apply replaces the running program's file with the staged binary, and the
// Companion beside it, where one is installed, with the staged one.
//
// The two go in together or not at all. The Companion goes in first and is
// taken back out if the program then cannot be put in, and the update stays
// staged for the next attempt.
func Apply(dir, exePath string) error {
	p, ok := Load(dir)
	if !ok {
		return errors.New("no update has been staged")
	}

	exePath, err := filepath.EvalSymlinks(exePath)
	if err != nil {
		return err
	}
	var undoCompanion func() error
	if p.Companion != "" && Companion != "" {
		target := filepath.Join(filepath.Dir(exePath), Companion)
		if _, err := os.Lstat(target); err == nil {
			if undoCompanion, err = replace(p.Companion, target); err != nil {
				return fmt.Errorf("put the new %s in place: %w", Companion, err)
			}
		}
	}
	if _, err := replace(p.Binary, exePath); err != nil {
		if undoCompanion != nil {
			if uerr := undoCompanion(); uerr != nil {
				return fmt.Errorf("%w; the new %s, already in place, could not be taken back out either: %v", err, Companion, uerr)
			}
		}
		return err
	}

	Discard(dir)
	return nil
}

// replace puts the staged file src at target, which may be running.
//
// A file there is moved aside rather than written over. Windows will not let
// an executable that is running be replaced, but it will let it be renamed, so
// moving it out of the way and putting the new one at the old name works while
// the program is still running from it. The moved-aside file is swept up by
// the next start, once nothing holds it open.
//
// The staged file is copied rather than renamed into place because the state
// directory and the installation are frequently on different volumes, and a
// rename across volumes fails.
//
// Every rename here waits out a moment's hold (rename). A virus scanner opens
// each program written, the copy landed beside the program among them, and a
// rename refused while it had that open rolled the update back, with advice to
// try again from an administrator shell that would have changed nothing.
//
// undo takes the new file back out: what was there before is put back, or,
// where there was nothing, the new file is removed.
func replace(src, target string) (undo func() error, err error) {
	// Landing the copy beside the program, rather than copying straight over
	// it, keeps the window in which the file exists but is incomplete off the
	// name that is about to be run.
	next := target + ".new"
	if err := copyFile(src, next); err != nil {
		return nil, fmt.Errorf("write the new version beside the old one: %w", err)
	}

	// Nothing is there to move aside.
	if _, err := os.Lstat(target); errors.Is(err, os.ErrNotExist) {
		if err := rename(next, target); err != nil {
			os.Remove(next)
			return nil, fmt.Errorf("put the new version in place: %w", err)
		}
		return func() error { return os.Remove(target) }, nil
	}

	// The running program normally goes to <name>.old, but what is there can
	// still be running itself: an instance started before one update runs
	// from it when a second is put in place, and Windows will neither delete
	// it nor rename anything over it. That one is left alone and this one
	// takes a name of its own, which the sweep clears as well.
	old := target + ".old"
	if err := os.Remove(old); err != nil && !errors.Is(err, os.ErrNotExist) {
		old = fmt.Sprintf("%s.old-%d", target, time.Now().UnixNano())
	}
	if err := rename(target, old); err != nil {
		os.Remove(next)
		return nil, fmt.Errorf("move the running version aside: %w", err)
	}
	if err := rename(next, target); err != nil {
		// Put back what was there. Leaving no program at all under the name
		// the user starts is far worse than failing to update — and when
		// even that fails, where the program went is the one thing they
		// need to be told.
		if rerr := rename(old, target); rerr != nil {
			return nil, fmt.Errorf("put the new version in place: %w; the previous version could not be put back either and is now %s. Rename it to %s to run flockdeck again", err, old, target)
		}
		os.Remove(next)
		return nil, fmt.Errorf("put the new version in place: %w", err)
	}
	// Nothing has started the new file yet, so it can simply be removed.
	return func() error {
		if err := os.Remove(target); err != nil {
			return err
		}
		return rename(old, target)
	}, nil
}

// Sweep removes the files previous Applies moved aside, the Companion's as
// well as the program's. It is
// called at startup, by which time nothing holds the old program open — or,
// for one an instance still running is using, fails to and leaves it for next
// time.
func Sweep(exePath string) {
	if exePath == "" {
		return
	}
	// Apply moves aside the file a link leads to, not the link, so that is
	// where its .old is. Started through a link -- which macOS reports as the
	// link -- this looked beside the link, and the old program stayed on disk.
	if p, err := filepath.EvalSymlinks(exePath); err == nil {
		exePath = p
	}
	sweepAside(exePath)
	if Companion != "" {
		sweepAside(filepath.Join(filepath.Dir(exePath), Companion))
	}
}

// sweepAside removes what an Apply moved aside from path.
func sweepAside(path string) {
	os.Remove(path + ".old")
	os.Remove(path + ".new")
	dir, base := filepath.Split(path)
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), base+".old-") {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	// The copy is renamed onto the name the program is started by, and that
	// name has just been vacated, so no file system treats the rename as the
	// replacement it is and flushes the data ahead of it. Without this a crash
	// soon after an update could leave an empty file where the program was.
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(dst)
		return err
	}
	return os.Chmod(dst, 0o755)
}
