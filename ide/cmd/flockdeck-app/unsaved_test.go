package main

import (
	"slices"
	"testing"

	"github.com/jmwri/flockdeck/ide/cmd/flockdeck-app/relaunch"
)

// With nothing unsaved an action goes ahead without a question; with unsaved
// edits it asks, saying they will be lost, and goes ahead only on yes.
func TestUnsavedEditsAreAskedAboutBeforeTheyAreLost(t *testing.T) {
	var asked []string
	answer := false
	g := &unsavedGuard{ask: func(title, message, yes string) bool {
		asked = append(asked, title+"|"+message+"|"+yes)
		return answer
	}}
	if !g.mayLeave("Quit Flockdeck?", "Quit") || len(asked) != 0 {
		t.Fatalf("nothing unsaved: asked %q", asked)
	}
	g.set(true)
	if g.mayLeave("Quit Flockdeck?", "Quit") {
		t.Fatal("went ahead on Cancel")
	}
	want := "Quit Flockdeck?|Flockdeck has unsaved edits, and they will be lost. Cancel to go back and save them.|Quit"
	if len(asked) != 1 || asked[0] != want {
		t.Fatalf("asked %q", asked)
	}
	answer = true
	if !g.mayLeave("Quit Flockdeck?", "Quit") {
		t.Fatal("did not go ahead on yes")
	}
	g.set(false)
	asked = nil
	if !g.mayLeave("Quit Flockdeck?", "Quit") || len(asked) != 0 {
		t.Fatalf("saved: asked %q", asked)
	}
}

type openWindow struct{}

func (openWindow) IsOpen() bool  { return true }
func (openWindow) Focused() bool { return true }

type quietTray struct{}

func (quietTray) SetRestartPending(bool) {}

type countRestarts struct{ n int }

func (r *countRestarts) Restart(string, bool) error { r.n++; return nil }

// The tray's Restart to update asks while edits are unsaved, and restarts
// only on yes; Quit with no host to ask the page asks the same, and Cancel
// leaves the app running.
func TestTheTraysRestartAndQuitAskAboutUnsavedEdits(t *testing.T) {
	r := &countRestarts{}
	answer := false
	var titles []string
	s := &appShell{link: &hostLink{}, updater: relaunch.New("v1.0.13", "", openWindow{}, quietTray{}, r)}
	s.unsaved.ask = func(title, _, _ string) bool { titles = append(titles, title); return answer }
	s.updater.HostVersion("v1.0.14")

	s.unsaved.set(true)
	s.RestartToUpdate()
	if r.n != 0 {
		t.Fatal("restarted on Cancel")
	}
	answer = true
	s.RestartToUpdate()
	if r.n != 1 {
		t.Fatalf("restarts on yes: %d", r.n)
	}

	answer = false
	s.Quit() // would end the app on yes, which this test has none of
	if s.quitting.Load() {
		t.Fatal("quit on Cancel")
	}
	if want := []string{"Restart Flockdeck to update?", "Restart Flockdeck to update?", "Quit Flockdeck?"}; !slices.Equal(titles, want) {
		t.Fatalf("asked %q", titles)
	}
}

// Closing the window loses the page's unsaved edits, unless the app is
// quitting, which asked already; the question is the one the tray asks,
// titled for closing.
func TestClosingTheWindowLosesUnsavedEditsUnlessQuitting(t *testing.T) {
	var asked []string
	s := &appShell{}
	s.unsaved.ask = func(title, _, yes string) bool { asked = append(asked, title+"|"+yes); return true }
	if s.closeLoses() {
		t.Error("nothing unsaved, and closing loses it")
	}
	s.unsaved.set(true)
	if !s.closeLoses() {
		t.Error("unsaved edits, and closing loses nothing")
	}
	if !s.mayClose() || !slices.Equal(asked, []string{"Close the window?|Close"}) {
		t.Errorf("asked %q", asked)
	}
	s.quitting.Store(true)
	if s.closeLoses() {
		t.Error("quitting, and asked again")
	}
}
