package main

import (
	"errors"
	"testing"
)

// A host slow to open at sign-in leaves the app in the tray, keeping it;
// only a start with no window and nothing to keep ends the app.
func TestAStartAtSignInStaysWhileTheHostIsKept(t *testing.T) {
	slow := errors.New("Flockdeck did not answer in 20s")
	for _, c := range []struct {
		err             error
		hidden, keeping bool
		want            bool
	}{
		{slow, true, true, false},
		{slow, true, false, true},
		{slow, false, false, false},
		{nil, true, false, false},
	} {
		if got := givesUp(c.err, c.hidden, c.keeping); got != c.want {
			t.Errorf("err %v, hidden %v, keeping %v: %v", c.err, c.hidden, c.keeping, got)
		}
	}
}
