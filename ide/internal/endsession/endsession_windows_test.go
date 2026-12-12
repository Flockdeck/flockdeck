package endsession

import (
	"sync/atomic"
	"testing"
	"time"
)

var sendMessage = user32.NewProc("SendMessageW")

// When Windows ends the session, the host is told to stop, and Windows waits
// for it to finish. A shutdown that another program called off stops nothing.
// The window goes once the host has stopped.
func TestTheEndOfTheSessionStopsTheHost(t *testing.T) {
	var stops atomic.Int32
	done := make(chan struct{})
	hwnd, err := watch(func() { stops.Add(1) }, done, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if r, _, _ := sendMessage.Call(hwnd, wmQueryEndSession, 0, 0); r != 1 {
		t.Errorf("WM_QUERYENDSESSION answered %d", r)
	}
	sendMessage.Call(hwnd, wmEndSession, 0, 0)
	if stops.Load() != 0 {
		t.Fatal("a called-off shutdown stopped the host")
	}

	ended := make(chan struct{})
	go func() {
		sendMessage.Call(hwnd, wmEndSession, 1, 0)
		close(ended)
	}()
	for stops.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	select {
	case <-ended:
		t.Fatal("the end of the session did not wait for the host")
	default:
	}
	close(done)
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("the end of the session still waits after the host stopped")
	}
	for gone := false; !gone; {
		mu.Lock()
		_, held := watchers[hwnd]
		mu.Unlock()
		gone = !held
		time.Sleep(time.Millisecond)
	}
}
