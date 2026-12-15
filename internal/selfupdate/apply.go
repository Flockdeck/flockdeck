package selfupdate

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// renamesOverRunning says whether a rename can put a file in place of a
// program that is running, as every system but Windows allows. A variable so
// that a test can take that path on Windows too.
var renamesOverRunning = runtime.GOOS != "windows"

// betweenRenames runs where replace has moved the old program aside and not
// yet the new one in: a test stops there, as a crash would.
var betweenRenames = func() {}

// Apply replaces the running program's file with the staged binary, and the
// Companion beside it, where one is installed, with the staged one.
//
// The two go in together or not at all. The Companion goes in first and is
// taken back out if the program then cannot be put in, and the update stays
// staged for the next attempt.
//
// A program running from a macOS app bundle, with a bundle staged, has the
// bundle's whole Contents folder replaced instead (swapContents), so that its
// Info.plist, signature and icon stay those of the programs beside them. One
// with no bundle staged is refused (Fits), and the update discarded.
func Apply(dir, exePath string) error {
	p, ok := Load(dir)
	if !ok {
		return errors.New("no update has been staged")
	}

	exePath, err := resolve(exePath)
	if err != nil {
		return err
	}
	if err := Fits(p, exePath); err != nil {
		Discard(dir)
		return err
	}
	if contents, ok := bundleContents(exePath); ok {
		if err := swapContents(p.Bundle, contents); err != nil {
			return err
		}
		Discard(dir)
		return nil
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

// ErrNotABundle is why a release that is a single program cannot replace a
// program running from Flockdeck.app.
var ErrNotABundle = errors.New("This version installs as a single program; download it from the releases page to switch back")

// Fits says whether the staged update p can replace the program at exePath:
// a program inside a macOS app bundle takes only a bundle, as writing a
// single program into it would break the bundle's signature.
func Fits(p *Pending, exePath string) error {
	exePath, err := resolve(exePath)
	if err != nil {
		return err
	}
	if _, ok := bundleContents(exePath); ok && p.Bundle == "" {
		return ErrNotABundle
	}
	return nil
}

// replace puts the staged file src at target, which may be running.
//
// On Windows a file there is moved aside rather than written over. Windows
// will not let an executable that is running be replaced, but it will let it
// be renamed, so moving it out of the way and putting the new one at the old
// name works while the program is still running from it. Elsewhere the new
// one is renamed over it, with the old one kept by a link. Either way the
// old one is swept up by the next start, once nothing holds it open.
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
	// Where a rename can replace a running program, the old one is kept by a
	// second name and the new one renamed straight over it, so the name
	// always holds one or the other. Moved aside first, a crash or power cut
	// between the two renames left nothing there to start. A file system
	// with no links takes the way Windows has to.
	if renamesOverRunning && os.Link(target, old) == nil {
		if err := rename(next, target); err != nil {
			os.Remove(next)
			os.Remove(old)
			return nil, fmt.Errorf("put the new version in place: %w", err)
		}
		return func() error { return rename(old, target) }, nil
	}
	if err := rename(target, old); err != nil {
		os.Remove(next)
		return nil, fmt.Errorf("move the running version aside: %w", err)
	}
	betweenRenames()
	if err := rename(next, target); err != nil {
		// Put back what was there. Leaving no program at all under the name
		// the user starts is far worse than failing to update. When even that
		// fails, where the program went is the one thing they need to be told.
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

// WritesIn is the folder Apply writes in to replace the program at exePath,
// for an update to check before it downloads anything: for a program in an
// app bundle, the bundle folder, beside whose Contents the new one is
// written; for any other, the folder of the program a link leads to.
func WritesIn(exePath string) (string, error) {
	exePath, err := resolve(exePath)
	if err != nil {
		return "", err
	}
	if contents, ok := bundleContents(exePath); ok {
		return filepath.Dir(contents), nil
	}
	return filepath.Dir(exePath), nil
}

// resolve is the program exePath leads to, through any links. Go cannot
// follow a Windows junction and fails, though the path opens; such a path is
// taken as it is, since what is written through it lands where it leads.
// Refused, a program reached through one could never be updated.
func resolve(exePath string) (string, error) {
	p, err := filepath.EvalSymlinks(exePath)
	if err == nil {
		return p, nil
	}
	if _, serr := os.Stat(exePath); serr == nil {
		return exePath, nil
	}
	return "", err
}

// bundleContents is the Contents folder of the app bundle exePath runs from,
// as X.app/Contents/MacOS/flockdeck, and whether it runs from one.
func bundleContents(exePath string) (string, bool) {
	macOS := filepath.Dir(exePath)
	contents := filepath.Dir(macOS)
	if filepath.Base(macOS) != "MacOS" || filepath.Base(contents) != "Contents" ||
		!strings.HasSuffix(filepath.Dir(contents), ".app") {
		return "", false
	}
	return contents, true
}

// swapContents puts the staged Contents folder in place of an installed
// bundle's, whole: the copy is written beside it as Contents.new and swapped
// with the installed one in one step, which then goes to Contents.old. A
// folder can be swapped while a program in it runs, which keeps running from
// the files it has open. A failure on the way leaves the installed bundle as
// it was, and the update staged; Sweep removes Contents.old at the next
// start.
//
// Where the system cannot swap two folders, the installed one is renamed to
// Contents.old and the copy into place, and a crash between the two leaves
// the bundle without its Contents.
func swapContents(staged, contents string) error {
	next := contents + ".new"
	if err := os.RemoveAll(next); err != nil {
		return fmt.Errorf("clear the copy an earlier attempt left: %w", err)
	}
	if err := copyTree(staged, next); err != nil {
		os.RemoveAll(next)
		return fmt.Errorf("write the new version beside the old one: %w", err)
	}
	old := contents + ".old"
	if err := os.RemoveAll(old); err != nil {
		old = fmt.Sprintf("%s.old-%d", contents, time.Now().UnixNano())
	}
	if exchange != nil && exchange(next, contents) == nil {
		// Left as Contents.new if this fails, which Sweep removes as well.
		_ = rename(next, old)
		return nil
	}
	if err := rename(contents, old); err != nil {
		os.RemoveAll(next)
		return fmt.Errorf("move the running version aside: %w", err)
	}
	if err := rename(next, contents); err != nil {
		if rerr := rename(old, contents); rerr != nil {
			return fmt.Errorf("put the new version in place: %w; the previous version could not be put back either and is now %s. Rename it to %s to run flockdeck again", err, old, contents)
		}
		os.RemoveAll(next)
		return fmt.Errorf("put the new version in place: %w", err)
	}
	return nil
}

// copyTree copies the folder src to dst, which must not exist, keeping each
// file's mode.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s is not a file", rel)
		}
		return copyFileMode(p, target, info.Mode().Perm())
	})
}

// Sweep removes the files previous Applies moved aside, the Companion's as
// well as the program's. It is called at startup, by which time nothing holds
// the old program open. A file an instance still running is using fails to go,
// and is left for next time.
func Sweep(exePath string) {
	if exePath == "" {
		return
	}
	// Apply moves aside the file a link leads to, not the link, so that is
	// where its .old is. Started through a link (which macOS reports as the
	// link), this looked beside the link, and the old program stayed on disk.
	if p, err := resolve(exePath); err == nil {
		exePath = p
	}
	if contents, ok := bundleContents(exePath); ok {
		sweepAside(contents)
	}
	sweepAside(exePath)
	if Companion != "" {
		sweepAside(filepath.Join(filepath.Dir(exePath), Companion))
	}
}

// sweepAside removes what an Apply moved aside from path, a file or a
// bundle's Contents folder, once Finish has put back one cut short.
func sweepAside(path string) {
	if Finish(path) != nil {
		// What is beside it is all there is of the program: kept.
		return
	}
	os.RemoveAll(path + ".old")
	os.RemoveAll(path + ".new")
	dir, base := filepath.Split(path)
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), base+".old-") {
			os.RemoveAll(filepath.Join(dir, e.Name()))
		}
	}
}

// Finish completes a replace of path that a crash or a power cut stopped
// between moving the old program aside and moving the new one in, which
// leaves nothing under the name it is started by. Where Windows cannot
// rename over a running program, the two steps are apart. The new one,
// <path>.new, is put in place: it was written whole, and flushed, before
// the old one was moved. Without it, the old one goes back. A path that is
// there is left alone, and so is one with neither beside it.
func Finish(path string) error {
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	for _, from := range []string{path + ".new", path + ".old"} {
		if _, err := os.Lstat(from); err == nil {
			return rename(from, path)
		}
	}
	return nil
}

func copyFile(src, dst string) error { return copyFileMode(src, dst, 0o755) }

func copyFileMode(src, dst string, mode fs.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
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
	return os.Chmod(dst, mode)
}
