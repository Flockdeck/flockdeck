package tunnel

import (
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/procstat"
	"github.com/jmwri/flockdeck/ide/proto"
)

// A paired phone that connects through the relay, calls and goes, again and
// again, leaves the goroutines and open handles where the first connections
// left them. The fake relay and the phone are in this process, so their share
// is counted too.
func TestPhonesThatConnectAndGoLeaveNothingRunning(t *testing.T) {
	if testing.Short() {
		t.Skip("connects a phone in cycles")
	}
	f := newFixture(t, nil)
	phone := f.pair(proto.RoleOwner)
	connectedRemote(t, f)
	visit := func() {
		t.Helper()
		c := f.client(phone)
		if resp := c.call("projects.list", nil); resp.Error != nil {
			t.Fatal(resp.Error)
		}
		c.c.Close()
	}
	procstat.Cycle(t, "a phone visit", 15, 6, visit)
}
