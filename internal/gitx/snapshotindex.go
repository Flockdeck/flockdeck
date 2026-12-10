package gitx

import (
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

// seedFromIndex is seedIndex, a variable so that a benchmark can leave the
// seeding out and measure what it saves.
var seedFromIndex = seedIndex

// seedIndex copies the checkout's real index to index and reports whether git
// can read the copy, and whether it holds unmerged entries. It only reads the
// real file: the lock beside it is never taken, so an agent committing at the
// same moment is not held up. A copy made while git replaces the file is torn
// or missing, which the checks catch, and the caller then builds the index from
// HEAD instead.
func seedIndex(ctx context.Context, dir string, env []string, index string) (seeded, unmerged bool) {
	out, _, err := runCapture(ctx, commandTimeout, dir, "rev-parse", "--git-path", "index")
	if err != nil {
		return false, false
	}
	real := strings.TrimSpace(out)
	if !filepath.IsAbs(real) {
		real = filepath.Join(dir, real)
	}
	if copyIndexRetrying(real, index) != nil {
		return false, false
	}
	// ls-files reads the whole index, which says it can be read, and lists only
	// its unmerged entries.
	var listed bytes.Buffer
	if _, err := runToEnv(ctx, commandTimeout, dir, env, nil, &listed, "ls-files", "--unmerged", "-z"); err != nil {
		return false, false
	}
	return true, listed.Len() > 0
}

// copyIndex copies the index file from to, keeping its modification time, and
// fails when what it read is not a whole index.
//
// The time matters: git decides which files it must read again, because they
// may have changed within the same instant the index was written, by comparing
// their times with the index file's, and a copy stamped with the time it was
// made would pass an edit made a moment before as unchanged.
func copyIndex(from, to string) error {
	f, err := os.Open(from)
	if err != nil {
		return err
	}
	defer f.Close()
	// Of the handle that was read, so the time is the file's that was copied
	// and not of one that replaced it since.
	info, err := f.Stat()
	if err != nil {
		return err
	}
	data := make([]byte, 0, info.Size())
	buf := bytes.NewBuffer(data)
	if _, err := buf.ReadFrom(f); err != nil {
		return err
	}
	if !indexIsWhole(buf.Bytes()) {
		return errors.New("the index was not read whole")
	}
	if err := os.WriteFile(to, buf.Bytes(), 0o600); err != nil {
		return err
	}
	return os.Chtimes(to, info.ModTime(), info.ModTime())
}

// indexIsWhole judges a copy of an index by the checksum git ends the file
// with, over everything before it, which git ls-files does not check: it read
// an index cut short and listed what was in it without complaint. The checksum
// is SHA-1 or, in a repository using SHA-256, that.
//
// A checksum of all zeros is what index.skipHash (set by feature.manyFiles)
// writes. It says nothing, so the copy is judged by its signature alone, and
// a torn copy of such an index is not caught here; ls-files is then all there is
// to stand between it and the snapshot, and a copy it cannot read falls back to
// HEAD. That is unverified against a file cut at an entry boundary.
func indexIsWhole(data []byte) bool {
	if len(data) < 12+sha1.Size || string(data[:4]) != "DIRC" {
		return false
	}
	if sum := sha1.Sum(data[:len(data)-sha1.Size]); bytes.Equal(sum[:], data[len(data)-sha1.Size:]) {
		return true
	}
	if len(data) >= 12+sha256.Size {
		sum := sha256.Sum256(data[:len(data)-sha256.Size])
		if bytes.Equal(sum[:], data[len(data)-sha256.Size:]) {
			return true
		}
	}
	// skipHash: the trailer is zeros, in either hash's width.
	zeros := func(n int) bool {
		return len(data) >= 12+n && bytes.Equal(data[len(data)-n:], make([]byte, n))
	}
	return zeros(sha1.Size) || zeros(sha256.Size)
}

// copyIndexFn is copyIndex, a variable so a test can make it fail once.
var copyIndexFn = copyIndex

// copyIndexRetrying is copyIndex, asked again once after 50 ms when the index could
// not be opened for a permission or sharing reason: an agent's git replacing it
// at that moment, which on Windows refuses a reader for an instant. Anything
// else, a half-written copy included, is not asked about again, and the caller
// builds the index from HEAD instead.
func copyIndexRetrying(from, to string) error {
	err := copyIndexFn(from, to)
	if err != nil && transientOpenError(err) {
		time.Sleep(50 * time.Millisecond)
		err = copyIndexFn(from, to)
	}
	return err
}

// transientOpenError says whether err is a file being refused to a reader for a
// moment: a permission error, or on Windows a sharing or lock violation.
func transientOpenError(err error) bool {
	if errors.Is(err, fs.ErrPermission) {
		return true
	}
	var errno syscall.Errno
	return runtime.GOOS == "windows" && errors.As(err, &errno) && (errno == 32 || errno == 33)
}
