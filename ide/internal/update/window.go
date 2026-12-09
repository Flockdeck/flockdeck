package update

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/internal/selfupdate"
	"github.com/jmwri/flockdeck/internal/store"
	"github.com/jmwri/flockdeck/internal/sysproc"
)

// The previous app's updater puts only the program in place, so a copy it
// updated has no window beside it. The window of the same release is fetched
// once, verified as an update is; until then the browser serves.

const offEnv = "FLOCKDECK_UPDATE"

// Off reports whether the environment has turned off what nobody asked for: the
// daily check and the fetch of a missing window. As in the old app, asking by
// "flockdeck update" or in Settings still works.
func Off() bool { return strings.EqualFold(os.Getenv(offEnv), "off") }

// lastTryFile holds when the window was last fetched for, and how it failed.
const lastTryFile = "last-try"

const windowRetry = 24 * time.Hour

// WindowDue reports whether the window may be fetched for now: not turned
// off, and not tried in the last day. dir is the one given as Options.Dir.
func WindowDue(dir string) bool {
	if Off() {
		return false
	}
	b, err := os.ReadFile(filepath.Join(dir, lastTryFile))
	if errors.Is(err, os.ErrNotExist) {
		return true
	}
	if err != nil {
		return false
	}
	first, _, _ := strings.Cut(string(b), "\n")
	at, err := time.Parse(time.RFC3339, first)
	// A time ahead of now is a clock that was put back.
	return err != nil || time.Since(at) >= windowRetry || time.Until(at) > windowRetry
}

// loads reports whether the window can start here. On Linux it needs a webview
// library that a machine may not have, and a window that cannot start would
// take the browser's place and show nothing. A variable for tests.
var loads = func(path string) error {
	if runtime.GOOS != "linux" {
		return nil
	}
	cmd := exec.Command("ldd", path)
	sysproc.NoWindow(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil || bytes.Contains(out, []byte("not found")) {
		return errors.New("a library the window needs is missing")
	}
	return nil
}

// FetchWindow puts the window of the running release beside o.Exe, if there is
// none there and WindowDue. Options.Dir is a directory for this alone, not the
// updater's. Nothing is installed unless the signature and checksum are right.
func (u *Updater) FetchWindow(ctx context.Context) error {
	if !u.Released() || selfupdate.Companion == "" {
		return nil
	}
	target := filepath.Join(filepath.Dir(u.o.Exe), selfupdate.Companion)
	if _, err := os.Lstat(target); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if !WindowDue(u.o.Dir) {
		return nil
	}
	// Recorded before anything can go wrong, so that nothing is tried again
	// and again. If it cannot be recorded, nothing is tried.
	stamp := time.Now().UTC().Format(time.RFC3339)
	record := filepath.Join(u.o.Dir, lastTryFile)
	if err := os.MkdirAll(u.o.Dir, 0o700); err != nil {
		return err
	}
	if err := store.WriteAtomic(record, []byte(stamp)); err != nil {
		return err
	}
	err := u.fetchWindow(ctx, target)
	if err != nil {
		_ = store.WriteAtomic(record, []byte(stamp+"\n"+err.Error()))
	}
	return err
}

func (u *Updater) fetchWindow(ctx context.Context, target string) error {
	if err := requireKey(); err != nil {
		return err
	}
	if err := writable(filepath.Dir(target)); err != nil {
		return err
	}
	rel, err := siteRelease(ctx, u.o.Current)
	if err != nil {
		list, err := releases(ctx, u.o.api)
		if err != nil {
			return err
		}
		if rel = find(list, u.o.Current); rel == nil {
			return errors.New("there is no release of this version")
		}
	}
	staged, err := selfupdate.StageChosen(ctx, rel, u.o.Dir)
	if err != nil {
		return err
	}
	defer selfupdate.Discard(u.o.Dir)
	if staged.Companion == "" {
		return errors.New("the release has no window for this machine")
	}
	if err := loads(staged.Companion); err != nil {
		return err
	}
	return place(staged.Companion, target)
}

// place copies the program at src to target so that target is only ever whole.
func place(src, target string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.CreateTemp(filepath.Dir(target), ".flockdeck-app-*")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name()) // gone already once renamed
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if err := os.Chmod(out.Name(), 0o755); err != nil {
		return err
	}
	return store.RenameWithRetry(out.Name(), target)
}
