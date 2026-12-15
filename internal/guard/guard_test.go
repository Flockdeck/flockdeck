package guard

import (
	"bytes"
	"context"
	"log"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// logTo sets the log for the test and gives what was said in it.
func logTo(t *testing.T) *syncBuffer {
	t.Helper()
	var b syncBuffer
	SetLog(log.New(&b, "", 0))
	t.Cleanup(func() { SetLog(nil) })
	return &b
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// A panic in a goroutine Go started ends that goroutine, with what it was
// doing, the panic and where it came from in the log; the test process,
// standing for the host, goes on. A goroutine's own deferred work is still
// done.
func TestAPanicInAGoroutineIsLoggedAndEndsOnlyIt(t *testing.T) {
	said := logTo(t)
	var wg sync.WaitGroup
	wg.Add(1)
	Go("reading an empty answer", func() {
		defer wg.Done()
		var lines []string
		_ = lines[0]
	})
	wg.Wait()
	// The goroutine's Done is done as the panic unwinds, before guard says it.
	for end := time.Now().Add(5 * time.Second); !strings.Contains(said.String(), "guard_test.go") && time.Now().Before(end); {
		time.Sleep(time.Millisecond)
	}
	for _, want := range []string{"panic in reading an empty answer", "index out of range", "guard_test.go"} {
		if !strings.Contains(said.String(), want) {
			t.Errorf("the log lacks %q:\n%s", want, said)
		}
	}
}

// Do gives a panic back as an error, for work that has someone to answer.
func TestDoGivesAPanicAsAnError(t *testing.T) {
	said := logTo(t)
	err := Do("a shared read", func() { panic("no answer") })
	if err == nil || !strings.Contains(err.Error(), "no answer") {
		t.Fatalf("error %v", err)
	}
	if !strings.Contains(said.String(), "panic in a shared read") {
		t.Errorf("not logged: %s", said)
	}
	if err := Do("nothing", func() {}); err != nil {
		t.Errorf("work that did not panic: %v", err)
	}
}

// fastLoops makes Loop's waits short for the test.
func fastLoops(t *testing.T) {
	t.Helper()
	wait, most := loopWait, loopWaitMost
	loopWait, loopWaitMost = time.Millisecond, 4*time.Millisecond
	t.Cleanup(func() {
		loopWait, loopWaitMost = wait, most
		stoppedMu.Lock()
		stopped = nil
		stoppedMu.Unlock()
	})
}

// A loop that panics is run again, and goes on; one that returns is done.
func TestALoopThatPanicsIsRunAgain(t *testing.T) {
	logTo(t)
	fastLoops(t)
	runs := 0
	Loop(t.Context(), "a watcher", func(context.Context) {
		if runs++; runs < 3 {
			panic("once more")
		}
	})
	if runs != 3 || len(Stopped()) != 0 {
		t.Fatalf("ran %d times, stopped %v", runs, Stopped())
	}
}

// A loop that panics every time is left stopped after loopRestarts, named
// by Stopped for the doctor and said in the log.
func TestALoopThatAlwaysPanicsStopsAndIsNamed(t *testing.T) {
	said := logTo(t)
	fastLoops(t)
	runs := 0
	Loop(t.Context(), "a poller", func(context.Context) { runs++; panic("always") })
	if runs != loopRestarts+1 {
		t.Errorf("ran %d times, want %d", runs, loopRestarts+1)
	}
	if got := Stopped(); !slices.Equal(got, []string{"a poller"}) {
		t.Errorf("stopped %v", got)
	}
	if !strings.Contains(said.String(), "a poller stopped for good") {
		t.Errorf("the log does not say it stopped:\n%s", said)
	}
}
