package main

import (
	"context"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/desk"
)

// A serve stopped by a signal is marked quit, so that a window does not start
// it again; one that ends for a restart is not.
func TestSignalMarksTheHostQuit(t *testing.T) {
	dir := t.TempDir()
	quitIfSignalled(context.Background(), dir)
	if desk.Quit(dir) {
		t.Fatal("marked quit with no signal")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	quitIfSignalled(ctx, dir)
	if !desk.Quit(dir) {
		t.Fatal("not marked quit after a signal")
	}
}
