package secure

// Pairing a new device through a link.

import (
	"context"
	"errors"
	"testing"
	"time"
)

func (f *fixture) openLink(d time.Duration) {
	expires := time.Now().Add(d)
	f.h.Pairing = func() (time.Time, bool) { return expires, true }
}

func (f *fixture) pair(t *testing.T) (*Conn, accepted, error) {
	d, h := pipe(t)
	ch := accept(f.h, h)
	c, err := DialPair(context.Background(), d, f.device, f.host.Fingerprint(), Timing{})
	return c, <-ch, err
}

func TestPairing(t *testing.T) {
	f := setup(t)
	f.device = newID(t) // not in the list
	f.openLink(time.Minute)
	dc, a, err := f.pair(t)
	if err != nil || a.err != nil {
		t.Fatal(err, a.err)
	}
	if !a.conn.Peer().Equal(f.device.Public()) || !dc.Peer().Equal(f.host.Public()) || a.conn.ALPN() != ALPNPair || a.role != "" {
		t.Fatal("wrong peers, protocol or role")
	}
	if f.list.known != 0 || f.list.admitted != 0 {
		t.Error("pairing touched the list")
	}
	ctx := context.Background()
	if err := dc.Write(ctx, []byte(`{"pair":{}}`)); err != nil {
		t.Fatal(err)
	}
	if got, err := a.conn.Read(ctx); err != nil || string(got) != `{"pair":{}}` {
		t.Fatal(string(got), err)
	}
	if err := dc.Write(ctx, make([]byte, maxSetup+1)); err == nil {
		t.Error("an API-sized message on a pairing connection")
	}
}

func TestPairingFingerprintMismatch(t *testing.T) {
	f := setup(t)
	f.openLink(time.Minute)
	d, h := pipe(t)
	ch := accept(f.h, h)
	c, err := DialPair(context.Background(), d, f.device, newID(t).Fingerprint(), Timing{})
	a := <-ch
	if c != nil || !errors.Is(err, ErrHostKey) {
		t.Fatal(err)
	}
	if a.conn != nil {
		if got, err := a.conn.Read(context.Background()); err == nil {
			t.Fatalf("the device sent %q", got)
		}
	}
}

func TestPairingNeedsAnOpenLink(t *testing.T) {
	f := setup(t)
	c, a, err := f.pair(t)
	if c != nil || a.conn != nil || !errors.Is(err, ErrVersion) {
		t.Error("with no link:", err, a.err)
	}
	f.openLink(-time.Second)
	if c, a, _ := f.pair(t); c != nil || a.conn != nil {
		t.Error("with an expired link")
	}
}

func TestPairingLimits(t *testing.T) {
	f := setup(t)
	f.openLink(time.Minute)
	var first *Conn
	for i := range 2 {
		_, a, err := f.pair(t)
		if err != nil || a.err != nil {
			t.Fatal(err, a.err)
		}
		if i == 0 {
			first = a.conn
		}
	}
	_, a, err := f.pair(t)
	wantRefused(t, a, ReasonBusy)
	if err == nil {
		t.Error("a third pairing connection")
	}
	first.Close()
	if _, a, err := f.pair(t); err != nil || a.err != nil {
		t.Error("the place was not given back:", err, a.err)
	}

	f = setup(t)
	f.openLink(500 * time.Millisecond)
	_, a, err = f.pair(t)
	if err != nil || a.err != nil {
		t.Fatal(err, a.err)
	}
	eventually(t, "closed at the link's expiry", func() bool { return closed(a.conn) })
}
