package gitx

import (
	"strings"
	"time"
)

// git diff rewrites the index when it finds a file's recorded stat data stale,
// whatever GIT_OPTIONAL_LOCKS says, by renaming a lock file over the index. A
// git status that opens the index as that happens fails on Windows with "index
// file open failed: Permission denied". Such a refusal is over in a moment, so
// the command is asked again.

// transientIndexError reports whether err is git being refused the index because
// something was replacing it at that moment, which is over in a moment. It is
// the two messages git gives for the index file itself: "index file open failed"
// and "<path>/index: Permission denied". A Permission denied about some other
// path that has "index" in its name (src/index.js, an index-notes folder) is a
// real failure, and is not retried.
func transientIndexError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "index file open failed") || strings.Contains(msg, "index: Permission denied")
}

// indexRetryWait is how long a command refused the index waits before asking
// again, and indexRetries how many times it asks again. A variable so a test need
// not wait.
var (
	indexRetryWait = 100 * time.Millisecond
	indexRetries   = 3
)

// retryIndex runs f, and again, up to indexRetries more times, while it fails
// for a transient refusal of the index.
func retryIndex(f func() error) error {
	err := f()
	for i := 0; i < indexRetries && transientIndexError(err); i++ {
		time.Sleep(indexRetryWait)
		err = f()
	}
	return err
}
