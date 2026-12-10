package desk

import (
	"testing"
	"time"
)

func TestKeeperStartsAHostThatWentAway(t *testing.T) {
	dir := t.TempDir()
	k := &Keeper{Dir: dir, Down: 10 * time.Second, Every: 15 * time.Second}
	at := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	step := func(d time.Duration, up bool) bool { at = at.Add(d); return k.Restart(at, up) }
	if step(0, true) || step(2*time.Second, false) || step(8*time.Second, false) {
		t.Fatal("started a host that has been away less than Down")
	}
	if !step(2*time.Second, false) {
		t.Fatal("did not start a host away for Down")
	}
	if step(10*time.Second, false) || !step(5*time.Second, false) {
		t.Fatal("not tried again once every Every")
	}
	// Back, then away again: Down counts from the new start.
	step(time.Second, true)
	if step(time.Second, false) {
		t.Fatal("started at once after the host came back")
	}
}

func TestKeeperLeavesAHostThatWasQuit(t *testing.T) {
	dir := t.TempDir()
	if err := MarkQuit(dir); err != nil {
		t.Fatal(err)
	}
	k := &Keeper{Dir: dir, Down: time.Second, Every: time.Second}
	at := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	for range 5 {
		at = at.Add(time.Minute)
		if k.Restart(at, false) {
			t.Fatal("started a host that was quit")
		}
	}
	if err := ClearQuit(dir); err != nil || Quit(dir) {
		t.Fatal(err)
	}
	if err := ClearQuit(dir); err != nil {
		t.Fatal("clearing twice:", err)
	}
	if !k.Restart(at.Add(time.Minute), false) {
		t.Fatal("not started once the mark was cleared")
	}
}
