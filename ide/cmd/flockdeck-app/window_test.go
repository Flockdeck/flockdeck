package main

import (
	"slices"
	"testing"
)

// Commands wait for a page that is loading, the latest of each kind only, so
// clicks while it loads do not all play out once it is ready. The page that
// says why there is no host never gets ready: a command then only opens the
// window, and none waits to be run on whatever page comes later.
func TestCommandsWaitOnlyForAPageThatLoads(t *testing.T) {
	var pending []command
	for _, c := range []command{
		{Kind: "session", ID: "a"},
		{Kind: "pair"},
		{Kind: "session", ID: "b"},
		{Kind: "pair"},
	} {
		pending = waiting(pending, c, "http://127.0.0.1:4100/")
	}
	want := []command{{Kind: "session", ID: "b"}, {Kind: "pair"}}
	if !slices.Equal(pending, want) {
		t.Errorf("waiting for the page: %v, want %v", pending, want)
	}
	if got := waiting(nil, command{Kind: "quit"}, ""); len(got) != 0 {
		t.Errorf("waiting for the error page: %v", got)
	}
}
