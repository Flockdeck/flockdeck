package main

import (
	"slices"
	"testing"
	"time"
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

// Closing the window with unsaved edits is cancelled and asked about, and
// closes only on yes, which lets that one close through and no later one;
// with nothing to lose it closes at once.
func TestClosingTheWindowAsksAboutUnsavedEdits(t *testing.T) {
	losing, answer := true, false
	asked := make(chan struct{}, 4)
	a := &appWindow{losing: func() bool { return losing }, leave: func() bool { yes := answer; asked <- struct{}{}; return yes }}
	cancels, closes := 0, make(chan struct{}, 4)
	closing := func() { a.onClosing(func() { cancels++ }, func() { closes <- struct{}{} }) }
	wait := func(c chan struct{}, what string) {
		t.Helper()
		select {
		case <-c:
		case <-time.After(5 * time.Second):
			t.Fatal(what)
		}
	}

	closing()
	wait(asked, "not asked")
	if cancels != 1 || len(closes) != 0 {
		t.Fatalf("on Cancel: cancelled %d, closed %d", cancels, len(closes))
	}
	answer = true
	closing()
	wait(asked, "not asked again")
	wait(closes, "not closed on yes")
	// The close that follows the yes goes through, and the next is asked about.
	closing()
	if cancels != 2 || len(asked) != 0 {
		t.Fatalf("after yes: cancelled %d, asked %d", cancels, len(asked))
	}
	closing()
	wait(asked, "a later close was not asked about")
	wait(closes, "a later close was not closed on yes")
	losing = false
	closing()
	if cancels != 3 || len(asked) != 0 {
		t.Fatalf("nothing to lose: cancelled %d, asked %d", cancels, len(asked))
	}
}
