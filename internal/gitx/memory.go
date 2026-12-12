package gitx

import (
	"errors"
	"io"
	"strings"
	"time"
)

// On a busy machine git can fail for want of memory before it does anything:
// Windows refuses to create the process when the paging file is full, and
// the runtime git for Windows is built on gives up while setting itself up.
// Either passes in a moment, so such a git is started once more after a
// pause. A git that failed for memory part way through is not, as it may
// have written something.

// memoryPause is how long git is given before its second start.
var memoryPause = 500 * time.Millisecond

// startMemoryMessages are what git, or the program that starts it on
// Windows, says when there was no memory to start in.
var startMemoryMessages = []string{
	"not enough memory for initialization",
	"paging file is too small",
}

// outOfMemoryAtStart reports whether git failed with err, having said
// stderr, because there was no memory to start it in.
func outOfMemoryAtStart(err error, stderr string) bool {
	for _, e := range noMemoryErrors {
		if errors.Is(err, e) {
			return true
		}
	}
	said := strings.ToLower(stderr)
	for _, m := range startMemoryMessages {
		if strings.Contains(said, m) {
			return true
		}
	}
	return false
}

// rewound reports whether in can be given to git again from its start:
// nothing, or a reader that can seek back.
func rewound(in io.Reader) bool {
	if in == nil {
		return true
	}
	s, ok := in.(io.Seeker)
	if !ok {
		return false
	}
	_, err := s.Seek(0, io.SeekStart)
	return err == nil
}
