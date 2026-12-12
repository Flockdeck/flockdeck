package main

import (
	"slices"
	"testing"
)

// What a restart passes, the app it starts reads back, and the arguments
// sign-in starts it with read as before.
func TestARestartsArgumentsReadBack(t *testing.T) {
	for _, s := range []startup{
		{background: true, after: 4242, updated: "v1.0.15"},
		{after: 7, updated: "v1.0.15"},
	} {
		if got := readArgs(restartArgs(s)); got != s {
			t.Errorf("%+v read back as %+v", s, got)
		}
	}
	if got := readArgs([]string{background}); got != (startup{background: true}) {
		t.Errorf("sign-in: %+v", got)
	}
	if got := readArgs(nil); got != (startup{}) {
		t.Errorf("no arguments: %+v", got)
	}
	if args := restartArgs(startup{after: 1, updated: "v1.0.15"}); slices.Contains(args, background) {
		t.Errorf("an open window restarts hidden: %v", args)
	}
}
