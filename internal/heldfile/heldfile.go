// Package heldfile waits out a file that another program has open for a
// moment, which on Windows stops it being replaced, renamed or deleted: a
// virus scanner or the search indexer reading a file just written, another
// editor, a build, or another Flockdeck saving the same file. Elsewhere an
// open file stands in the way of none of these, so nothing is waited for.
package heldfile

import (
	"errors"
	"time"
)

// Budget is how long Retry keeps trying, and Hold is for the tests of other
// packages to outlast.
//
// It is a length of time and not a count of tries, because what decides it
// is how long somebody else keeps the file, not how many times it is asked.
// Measured with four writers on one state folder, most holds were gone by
// the first retry and the tail reached eight tries. A second is a long time
// for a save to take; losing it is worse, and a change that is never going
// to work fails on every try anyway.
const Budget = time.Second

// maxDelay caps the wait between tries: backing off to a cap, rather than
// doubling without one, spends the same second on more tries, which a
// sparse tail of long holds needs.
const maxDelay = 32 * time.Millisecond

// Why is the likely cause of a change Windows refused for a file in use,
// for a message that ends in what to do.
const Why = "another program may have it open, such as a virus scanner, the search indexer, an editor or a build"

// Retry runs change, which replaces, renames or removes a file, again while
// Windows refuses it for a file another program has open, for at most
// Budget. Any other failure comes back at once: a missing file, a folder in
// the way or a read-only disk will be just as true a second from now.
func Retry(change func() error) error {
	deadline := time.Now().Add(Budget)
	delay := time.Millisecond
	for {
		err := change()
		if err == nil || !Is(err) || time.Now().After(deadline) {
			return err
		}
		time.Sleep(delay)
		delay = min(delay*2, maxDelay)
	}
}

// ErrUnsupported is what Hold gives where an open file stands in the way of
// nothing.
var ErrUnsupported = errors.New("only Windows keeps an open file from being changed")
