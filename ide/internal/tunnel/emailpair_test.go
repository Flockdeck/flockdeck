package tunnel

import (
	"context"
	"encoding/base64"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/secure"
)

// emailFixture is a host that takes devices paired by email while on is set,
// and records the peer of each one it is handed.
func emailFixture(t *testing.T) (*fixture, *atomic.Bool, chan secure.PublicKeys) {
	t.Helper()
	on, handed := &atomic.Bool{}, make(chan secure.PublicKeys, 4)
	on.Store(true)
	f := newFixture(t, func(c *Config) {
		c.EmailPairing = on.Load
		c.EmailPair = func(_ context.Context, c *secure.Conn) { handed <- c.Peer() }
	})
	f.start()
	return f, on, handed
}

func (r *relay) heard(msg string) func() bool {
	return r.with(func() bool { return slices.Contains(r.rejected, msg) })
}

func statedOf(id *secure.Identity) string {
	fp := id.Fingerprint()
	return base64.RawURLEncoding.EncodeToString(fp[:])
}

// The relay is told the setting on connecting and each time it changes.
func TestTheRelayIsToldTheEmailPairingSetting(t *testing.T) {
	f, on, _ := emailFixture(t)
	eventually(t, "the setting on connecting", f.relay.heard(`{"on":true,"type":"emailPairing"}`))
	on.Store(false)
	f.host.EmailPairingChanged()
	eventually(t, "the setting after a change", f.relay.heard(`{"on":false,"type":"emailPairing"}`))
}

// A host with no email pairing tells the relay nothing of it.
func TestAHostWithoutEmailPairingSaysNothingOfIt(t *testing.T) {
	f := newFixture(t, nil)
	f.start()
	time.Sleep(100 * time.Millisecond)
	f.relay.mu.Lock()
	defer f.relay.mu.Unlock()
	if len(f.relay.rejected) != 0 {
		t.Errorf("told the relay %v", f.relay.rejected)
	}
}

// A device whose key the relay stated is handed to EmailPair with that key,
// after a handshake on flockdeck-pair/1 in which it pinned the host's keys.
func TestAStatedDeviceIsHandedOver(t *testing.T) {
	f, _, handed := emailFixture(t)
	dev := newIdentity(t)
	raw := f.relay.connect(`"emailPair":{"fingerprint":"` + statedOf(dev) + `"}`)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := secure.DialEmailPair(ctx, raw, dev, secure.Timing{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if c.Peer().Fingerprint() != f.hostID.Fingerprint() {
		t.Error("the device pinned keys that are not the host's")
	}
	select {
	case peer := <-handed:
		if peer.Fingerprint() != dev.Fingerprint() {
			t.Error("handed over another key")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("not handed over")
	}
}

// A device with keys other than those stated is refused, and nothing is
// handed over.
func TestADeviceWithOtherKeysThanStatedIsRefused(t *testing.T) {
	f, _, handed := emailFixture(t)
	raw := f.relay.connect(`"emailPair":{"fingerprint":"` + statedOf(newIdentity(t)) + `"}`)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if c, err := secure.DialEmailPair(ctx, raw, newIdentity(t), secure.Timing{}); err == nil {
		c.Close()
	}
	eventually(t, "the refusal", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return slices.Contains(f.refused, secure.ReasonStated)
	})
	select {
	case <-handed:
		t.Error("handed over")
	default:
	}
}

// A stated key that is not a fingerprint has the tunnel rejected.
func TestAMalformedStatedKeyIsRejected(t *testing.T) {
	f, _, _ := emailFixture(t)
	f.relay.tell(`{"type":"open","tunnel":"bad1","emailPair":{"fingerprint":"short"}}`)
	eventually(t, "the reject", f.relay.heard(`{"tunnel":"bad1","type":"reject"}`))
}

// A machine with the setting off rejects a device the relay states, though the
// relay may not yet have heard the setting changed.
func TestAHostWithEmailPairingOffRejectsAStatedDevice(t *testing.T) {
	f, on, handed := emailFixture(t)
	on.Store(false)
	f.relay.tell(`{"type":"open","tunnel":"off1","emailPair":{"fingerprint":"` + statedOf(newIdentity(t)) + `"}}`)
	eventually(t, "the reject", f.relay.heard(`{"tunnel":"off1","type":"reject"}`))
	select {
	case <-handed:
		t.Error("handed over")
	default:
	}
}
