package trust

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
)

func TestConnectionsPerDeviceAreCapped(t *testing.T) {
	f := setup(t)
	dev, _ := f.device("phone", proto.RoleWatch)
	for i := range 4 {
		if _, _, _, err := f.connect(dev); err != nil {
			t.Fatal(i, err)
		}
	}
	if _, host, _, err := f.connect(dev); err == nil || host != nil {
		t.Fatal("a fifth connection of one device")
	}
}

func TestWatchDevicesCannotTakeEveryTunnel(t *testing.T) {
	f := setup(t)
	taken := 0
	for i := range 8 {
		dev, _ := f.device(fmt.Sprint("watch ", i), proto.RoleWatch)
		for range 4 {
			if _, host, _, err := f.connect(dev); err == nil && host != nil {
				taken++
			}
		}
	}
	if taken != maxWatchLive {
		t.Fatalf("watch devices hold %d connections", taken)
	}
	owner, _ := f.device("laptop", proto.RoleOwner)
	if _, _, _, err := f.connect(owner); err != nil {
		t.Fatal("the owner is locked out:", err)
	}
}

func TestSilentPairingConnectionIsClosedSoon(t *testing.T) {
	f := setup(t, func(o *Options) { o.SecretTimeout = 200 * time.Millisecond })
	l := f.link()
	a, b := f.dialPair(), f.dialPair()
	for _, p := range []*pairing{a, b} {
		select {
		case <-p.done:
		case <-time.After(30 * time.Second):
			t.Fatal("a silent pairing connection kept its place")
		}
	}
	c := f.dialPair()
	c.send(t, request(secretOf(l), "real"))
	if got := c.reply(); got != "pending" {
		t.Fatalf("answered %q", got)
	}
}

func TestDeviceListIsCapped(t *testing.T) {
	f := setup(t)
	for i := range maxDevices {
		f.added(fmt.Sprint("id", i), proto.RoleWatch, Shell, Shell)
	}
	_, err := f.s.StartPairing(t.Context(), "https://app.example", f.id.Fingerprint(), Shell)
	if err == nil || !strings.Contains(err.Error(), "revoke") {
		t.Fatal("a 65th device was invited:", err)
	}
}

// A link expires when the clock says, after a sleep too. The time a link
// hands out kept a reading of the monotonic clock, which on Linux and macOS
// stops while the computer sleeps, and Go compares by it when both times have
// one: a link opened before a night's sleep was open on waking, and a
// reconnect to the relay opened its rendezvous again. A sleep cannot be
// made here, so what is checked is that the expiry has no such reading.
func TestALinkExpiresByTheClockAcrossASleep(t *testing.T) {
	f := setup(t)
	if _, err := f.s.StartPairing(t.Context(), "https://app.example", f.id.Fingerprint(), Shell); err != nil {
		t.Fatal(err)
	}
	expires, open := f.s.Pairing()
	if !open {
		t.Fatal("no link open")
	}
	if expires != expires.Round(0) {
		t.Errorf("the link expires by the monotonic clock: %s", expires)
	}
	_, expires, _ = f.s.Rendezvous()
	if expires != expires.Round(0) {
		t.Errorf("the rendezvous expires by the monotonic clock: %s", expires)
	}
}
