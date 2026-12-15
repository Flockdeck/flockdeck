package gitx

import (
	"bytes"
	"context"
	"errors"
	"time"
)

// GrepQuery is what GrepFiles looks for: lines that hold each of Texts, as
// fixed text. IgnoreCase folds ASCII letters only, as git does.
type GrepQuery struct {
	Texts      []string
	IgnoreCase bool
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
