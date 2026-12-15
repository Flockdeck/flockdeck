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
