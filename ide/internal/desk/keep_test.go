package desk

import (
	"testing"
	"time"
)

func TestKeeperStartsAHostThatWentAway(t *testing.T) {
	dir := t.TempDir()
	k := &Keeper{Dir: dir, Down: 10 * time.Second, Every: 15 * time.Second, Most: time.Hour, Steady: time.Minute}
	at := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	step := func(d time.Duration, up bool) bool { at = at.Add(d); return k.Restart(at, up) }
	if step(0, true) || step(2*time.Second, false) || step(8*time.Second, false) {
		t.Fatal("started a host that has been away less than Down")
	}
	if !step(2*time.Second, false) {
		t.Fatal("did not start a host away for Down")
	}
	if step(10*time.Second, false) || !step(5*time.Second, false) {
		t.Fatal("not tried again after Every")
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
	k := &Keeper{Dir: dir, Down: time.Second, Every: time.Second, Most: time.Second, Steady: time.Second}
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

// A host that fails as it starts, or soon after, is started again less and
// less often, up to Most; one that then stays up for Steady starts afresh.
func TestKeeperBacksOffAHostThatKeepsFailing(t *testing.T) {
	k := &Keeper{Dir: t.TempDir(), Down: 10 * time.Second, Every: 15 * time.Second, Most: time.Minute, Steady: 5 * time.Minute}
	at := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	var starts []time.Duration
	begin := at
	for range 600 {
		at = at.Add(time.Second)
		// Up for a moment after each start, as a host that crashes soon after.
		up := len(starts) > 0 && at.Sub(begin)-starts[len(starts)-1] == 3*time.Second
		if k.Restart(at, up) {
			starts = append(starts, at.Sub(begin))
		}
	}
	var gaps []time.Duration
	for i := 1; i < len(starts); i++ {
		gaps = append(gaps, starts[i]-starts[i-1])
	}
	want := []time.Duration{15 * time.Second, 30 * time.Second, time.Minute, time.Minute}
	for i, w := range want {
		if i >= len(gaps) || gaps[i] < w {
			t.Fatalf("gaps between starts %v, want them at least %v", gaps, want)
		}
	}
	for _, g := range gaps {
		if g > time.Minute+10*time.Second {
			t.Fatalf("a gap of %v is over Most: %v", g, gaps)
		}
	}

	for range int((5*time.Minute)/time.Second) + 1 {
		at = at.Add(time.Second)
		k.Restart(at, true)
	}
	if k.Waiting() != 0 {
		t.Fatalf("still waiting %v after staying up for Steady", k.Waiting())
	}
}
