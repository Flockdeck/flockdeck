package files

import (
	"testing"
	"time"
)

// One poll slowed by a busy moment does not stop the watcher looking for
// longer than maxPollWait, and the waits come back down as the polls do.
// Polls that stay slow are still waited longer for, and under overload
// looking takes at most a third of the time.
func TestThePollWaitFollowsTheDiskNotOneSlowPoll(t *testing.T) {
	var p pace
	for range 20 {
		if w := p.next(10 * time.Millisecond); w != pollEvery {
			t.Fatalf("after fast polls the wait is %v, want %v", w, pollEvery)
		}
	}
	if w := p.next(4800 * time.Millisecond); w > maxPollWait {
		t.Fatalf("after one poll of 4.8 s the wait is %v, past %v", w, maxPollWait)
	}
	var back int
	for back = 1; p.next(10*time.Millisecond) > pollEvery; back++ {
		if back == 20 {
			t.Fatal("the wait did not come back to pollEvery after 20 fast polls")
		}
	}

	var slow pace
	var w time.Duration
	for range 20 {
		w = slow.next(500 * time.Millisecond)
	}
	if w < 4500*time.Millisecond || w > 5*time.Second {
		t.Errorf("after steady polls of 500 ms the wait is %v, want about 5 s", w)
	}
	var over pace
	for range 20 {
		w = over.next(8 * time.Second)
	}
	if took := 8 * time.Second; took*3 > took+w {
		t.Errorf("after steady polls of 8 s the wait is %v: looking takes over a third of the time", w)
	}
}
