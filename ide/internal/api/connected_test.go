package api

import (
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
)

// A loop that only tells windows waits on Connected: closed while a
// connection is open, and open again once the last one has gone.
func TestConnectedIsClosedWhileAConnectionIsOpen(t *testing.T) {
	s := New(Options{})
	connected := func() bool {
		select {
		case <-s.Connected():
			return true
		default:
			return false
		}
	}
	if connected() {
		t.Fatal("connected with no connection")
	}
	t.Run("one open", func(t *testing.T) {
		connect(t, s, proto.RoleOwner)
		for end := time.Now().Add(5 * time.Second); !connected(); time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("not connected with a connection open")
			}
		}
	})
	if connected() {
		t.Fatal("still connected after the connection closed")
	}
}
