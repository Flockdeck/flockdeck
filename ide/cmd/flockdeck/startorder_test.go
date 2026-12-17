package main

import (
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
)

// The host answers a window before it reads the temporary folder for what
// another host left of git's scratch work: a folder that may hold thousands
// of entries, which nothing a window asks for first needs.
func TestTheHostAnswersBeforeSweepingGitsTemporaryFolders(t *testing.T) {
	freshState(t)
	answered := make(chan struct{})
	first := make(chan bool, 1)
	sweep := sweepGitTemp
	t.Cleanup(func() { sweepGitTemp = sweep })
	sweepGitTemp = func(time.Duration) int {
		select {
		case <-answered:
			first <- true
		case <-time.After(10 * time.Second):
			first <- false
		}
		return 0
	}
	c := serveHere(t).dial(t)
	c.call(t, "projects.list", proto.Empty{}, nil)
	close(answered)
	if !<-first {
		t.Error("the host swept git's temporary folders before it answered")
	}
}
