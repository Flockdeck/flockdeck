package gitx

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// GrepQuery is what GrepFiles looks for: lines that hold each of Texts, as
// fixed text. IgnoreCase folds ASCII letters only, as git does. Index looks
// in what the index holds of each file, not in the file: see
// IndexHoldsWorkingTree.
type GrepQuery struct {
	Texts      []string
	IgnoreCase bool
	Index      bool
}

// grepTimeout bounds one GrepFiles. A search of a large repository reads every
// file git tracks; the caller's ctx stops it sooner.
const grepTimeout = 5 * time.Minute

// errGrepStopped is what the writer gives git's output once each said stop.
var errGrepStopped = errors.New("gitx: grep stopped")

// GrepFiles hands each tracked file under dir that has a line matching q, by
// its path from dir, to each, as git finds them, in git's order, which is the
// index's, sorted. Binary files are given too: what counts as binary is the
// caller's to say. When each says stop, git is stopped. Finding nothing is
// no error.
func GrepFiles(ctx context.Context, dir string, q GrepQuery, each func(path string) (stop bool)) error {
	// grep.fullName in a user's configuration would name files from the top
	// of the repository, not from dir.
	args := []string{"-c", "grep.fullName=false", "grep", "-l", "-z", "--no-color", "-F"}
	if q.Index {
		args = append(args, "--cached")
	}
	if q.IgnoreCase {
		args = append(args, "-i")
	}
	for i, t := range q.Texts {
		if i > 0 {
			args = append(args, "--and")
		}
		args = append(args, "-e", t)
	}
	args = append(args, "--")
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	out := &records{each: each, stop: cancel}
	_, err := runTo(ctx, grepTimeout, dir, nil, out, args...)
	switch {
	case out.stopped:
		return nil
	case exitCode(err) == 1 && out.buf.Len() == 0 && out.seen == 0:
		return nil // nothing matched
	}
	return err
}

// records splits what git writes into NUL-ended records as they come.
type records struct {
	each    func(string) bool
	stop    func()
	buf     bytes.Buffer // the start of a record not yet ended
	seen    int
	stopped bool
}

func (r *records) Write(p []byte) (int, error) {
	if r.stopped {
		return 0, errGrepStopped
	}
	r.buf.Write(p)
	for {
		i := bytes.IndexByte(r.buf.Bytes(), 0)
		if i < 0 {
			return len(p), nil
		}
		rec := string(r.buf.Next(i + 1)[:i])
		r.seen++
		if r.each(rec) {
			r.stopped = true
			r.stop()
			return 0, errGrepStopped
		}
	}
}

func (r *records) String() string { return r.buf.String() }

// IndexHoldsWorkingTree says whether what the index holds of a tracked file
// is the file, for each file that git status says is unchanged, so that
// GrepFiles can read the index's objects in place of the files. On Windows
// git grep opened each of 100,000 files in 31 to 36 s, and read the same
// text from the index in 1 s. A filter makes the two differ, as Git LFS and
// git-crypt do, and one applies only where an attributes file names it: a
// repository with any is read from its files. So is one whose configuration
// runs a program to compare files (see UnsafeReadConfig), as WorkingChanges
// would.
func IndexHoldsWorkingTree(ctx context.Context, dir string) bool {
	if UnsafeReadConfig(ctx, dir) != nil {
		return false
	}
	tracked, err := runEnvOut(ctx, dir, nil, "ls-files", "-z", "--full-name", "--", ":(top,glob)**/.gitattributes")
	if err != nil {
		return false
	}
	top, err := runEnvOut(ctx, dir, nil, "rev-parse", "--show-toplevel", "--git-path", "info/attributes")
	if err != nil {
		return false
	}
	lines := strings.Split(top, "\n")
	if len(lines) != 2 {
		return false
	}
	info := strings.TrimSpace(lines[1])
	if !filepath.IsAbs(info) {
		info = filepath.Join(dir, info)
	}
	files := []string{info}
	for _, p := range strings.Split(tracked, "\x00") {
		if p != "" {
			files = append(files, filepath.Join(strings.TrimSpace(lines[0]), filepath.FromSlash(p)))
		}
	}
	// The user's own attributes file, where git looks for it by default when
	// core.attributesFile is not set.
	if own, err := runEnvOut(ctx, dir, nil, "config", "--path", "core.attributesFile"); err == nil && strings.TrimSpace(own) != "" {
		files = append(files, strings.TrimSpace(own))
	} else if home := os.Getenv("XDG_CONFIG_HOME"); home != "" {
		files = append(files, filepath.Join(home, "git", "attributes"))
	} else if home, err := os.UserHomeDir(); err == nil {
		files = append(files, filepath.Join(home, ".config", "git", "attributes"))
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return false
		}
		if bytes.Contains(data, []byte("filter=")) {
			return false
		}
	}
	return true
}

// WorkingChanges lists the tracked files under dir that the working tree
// changed or removed, from the index, by their paths from dir. A submodule
// counts only when its commit moved.
func WorkingChanges(ctx context.Context, dir string) ([]string, error) {
	if err := UnsafeReadConfig(ctx, dir); err != nil {
		return nil, err
	}
	prefix, err := runEnvOut(ctx, dir, nil, "rev-parse", "--show-prefix")
	if err != nil {
		return nil, err
	}
	out, err := runEnvOut(ctx, dir, nil, "--no-optional-locks", "status", "--porcelain=v2", "-z", "--untracked-files=no", "--ignore-submodules=dirty", "--no-renames", "--", ".")
	if err != nil {
		return nil, err
	}
	// Status names files from the top of the repository.
	paths := workPaths(out)
	for i, p := range paths {
		paths[i] = strings.TrimPrefix(p, prefix)
	}
	return paths, nil
}
