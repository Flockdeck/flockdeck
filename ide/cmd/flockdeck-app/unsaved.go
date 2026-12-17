package main

import "sync/atomic"

// unsavedGuard knows whether the page has edits not yet saved, as it last said
// (flockdeck:unsaved), and asks before an action that would lose them. Those
// edits are only in the page, so ending the app ends them.
type unsavedGuard struct {
	on atomic.Bool
	// ask shows a question with a button for yes and Cancel, which is the
	// default, and reports whether yes was chosen. It waits for the answer, so
	// it is not called on the GUI thread.
	ask func(title, message, yes string) bool
}

// unsavedLoss is what the question says, whatever is about to happen.
const unsavedLoss = "Flockdeck has unsaved edits, and they will be lost. Cancel to go back and save them."

func (g *unsavedGuard) set(on bool) { g.on.Store(on) }

// pending reports whether the page has unsaved edits.
func (g *unsavedGuard) pending() bool { return g.on.Load() }

// mayLeave reports whether to go on with an action that ends the page: at once
// with nothing unsaved, or once the person chooses yes.
func (g *unsavedGuard) mayLeave(title, yes string) bool {
	return !g.on.Load() || g.ask(title, unsavedLoss, yes)
}
