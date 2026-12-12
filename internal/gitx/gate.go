package gitx

import (
	"context"
	"runtime"
	"sync"
)

// Every git this process starts takes a place at the gate first, so that
// opening a folder of repositories does not start thirty at once, each slower
// for the others. Work nobody is looking at, a sweep for instance, says so
// with Background: it waits while a read for the screen does, and holds at
// most half the places, so a read the window waits on finds one soon.
//
// A command that goes out to the network is not held here: it waits on the
// other end, not on this computer, and can take minutes.

var gate = newGate(max(4, runtime.NumCPU()))

// networkCommands are the subcommands that wait on a remote.
var networkCommands = map[string]bool{"push": true, "pull": true, "fetch": true, "ls-remote": true, "clone": true}

type backgroundKey struct{}

// Background marks the git ctx runs as work no one is waiting on.
func Background(ctx context.Context) context.Context {
	return context.WithValue(ctx, backgroundKey{}, true)
}

func isBackground(ctx context.Context) bool {
	b, _ := ctx.Value(backgroundKey{}).(bool)
	return b
}

// gated is a limit on how many git run at once, with the foreground first.
type gated struct {
	mu         sync.Mutex
	free       int
	background int // background runs holding a place
	maxBack    int
	front      []chan struct{}
	back       []chan struct{}
}

func newGate(places int) *gated {
	return &gated{free: places, maxBack: max(1, places/2)}
}

// enter waits for a place, or for ctx to end, and returns what gives it up.
func (g *gated) enter(ctx context.Context, background bool) (leave func(), err error) {
	leave = func() { g.leave(background) }
	g.mu.Lock()
	if g.mayEnter(background) {
		g.take(background)
		g.mu.Unlock()
		return leave, nil
	}
	ready := make(chan struct{})
	if background {
		g.back = append(g.back, ready)
	} else {
		g.front = append(g.front, ready)
	}
	g.mu.Unlock()
	select {
	case <-ready:
		return leave, nil
	case <-ctx.Done():
		// ready is closed only under mu, so this says for certain whether a
		// place was given meanwhile.
		g.mu.Lock()
		select {
		case <-ready:
			// Given a place as ctx ended: it goes to the next in line.
			g.mu.Unlock()
			g.leave(background)
		default:
			g.drop(ready, background)
			g.mu.Unlock()
		}
		return nil, ctx.Err()
	}
}

// mayEnter says whether a run may take a free place now. The caller holds mu.
func (g *gated) mayEnter(background bool) bool {
	if g.free == 0 {
		return false
	}
	if !background {
		return true
	}
	return len(g.front) == 0 && g.background < g.maxBack
}

func (g *gated) take(background bool) {
	g.free--
	if background {
		g.background++
	}
}

// leave gives a place to the first waiting for the screen, else to the first
// background run that may have it, else back to the gate.
func (g *gated) leave(background bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.free++
	if background {
		g.background--
	}
	switch {
	case len(g.front) > 0:
		next := g.front[0]
		g.front = g.front[1:]
		g.take(false)
		close(next)
	case len(g.back) > 0 && g.background < g.maxBack:
		next := g.back[0]
		g.back = g.back[1:]
		g.take(true)
		close(next)
	}
}

// drop takes a waiter that gave up out of line. The caller holds mu.
func (g *gated) drop(ready chan struct{}, background bool) {
	line := &g.front
	if background {
		line = &g.back
	}
	for i, c := range *line {
		if c == ready {
			*line = append((*line)[:i:i], (*line)[i+1:]...)
			return
		}
	}
}
