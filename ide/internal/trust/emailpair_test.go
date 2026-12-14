package trust

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/secure"
	"github.com/jmwri/flockdeck/ide/proto"
)

// emailPairing is a device pairing by email, and the host's refusal if it
// refused the tunnel.
type emailPairing struct {
	*pairing
	refused chan error
}

// dialEmailPair opens a tunnel for dev as the relay does for a pairing by
// email, with stated as the key the relay stated, and serves it.
func (f *fixture) dialEmailPair(dev *secure.Identity, stated secure.Fingerprint) *emailPairing {
	f.t.Helper()
	p := &emailPairing{pairing: &pairing{dev: dev, done: make(chan struct{})}, refused: make(chan error, 1)}
	d, h := pipe(f.t)
	go func() {
		defer close(p.done)
		conn, err := f.host.AcceptStated(context.Background(), h, stated)
		p.refused <- err
		if err == nil {
			f.s.ServeEmailPairing(context.Background(), conn)
		}
	}()
	c, err := secure.DialEmailPair(context.Background(), d, dev, secure.Timing{})
	if err != nil {
		p.c = nil
		return p
	}
	p.c = c
	f.t.Cleanup(func() { c.Close() })
	return p
}

func emailRequest(name string) string {
	b, _ := json.Marshal(map[string]any{"pair": map[string]any{"name": name}})
	return string(b)
}

// A machine takes a device paired by email from the start, as a Watch
// device, verified, listed as paired by email with a notice, and the device
// then connects as Watch with the host keys it pinned.
func TestAFreshMachineTakesAnEmailPairedDeviceAsWatch(t *testing.T) {
	f := setup(t)
	if !f.s.EmailPairing() {
		t.Fatal("email pairing is off on a fresh machine")
	}
	told := 0
	f.s.OnEmailPaired(func() { told++ })
	dev := identity(t)
	p := f.dialEmailPair(dev, dev.Fingerprint())
	if p.c == nil {
		t.Fatalf("the pairing was refused: %v", <-p.refused)
	}
	if p.c.Peer().Fingerprint() != f.id.Fingerprint() {
		t.Fatal("the device pinned keys that are not the host's")
	}
	p.send(t, emailRequest("phone"))
	if got := p.reply(); got != "pending" {
		t.Fatalf("first answer %q, want pending", got)
	}
	if got := p.reply(); got != "verified" {
		t.Fatalf("second answer %q, want verified", got)
	}

	list, _ := f.s.List()
	if len(list) != 1 || list[0].Pending || list[0].Role != proto.RoleWatch || list[0].AddedBy != Email || list[0].VerifiedBy != Email {
		t.Fatalf("listed %+v, want one verified Watch device added by email", list)
	}
	if n := f.s.Notices(); len(n) != 1 || n[0].Kind != NoticeEmail {
		t.Errorf("notices %+v, want one for a device paired by email", n)
	}
	if told != 1 {
		t.Errorf("the push was told of %d devices added by email, want 1", told)
	}
	if len(f.s.Routes()) != 1 {
		t.Errorf("routes %v, want the device's", f.s.Routes())
	}
	_, _, role, err := f.connect(dev)
	if err != nil || role != proto.RoleWatch {
		t.Fatalf("connecting afterwards: role %q, %v", role, err)
	}
}

// With the setting off, a device paired by email is not taken.
func TestEmailPairingOffRefusesTheDevice(t *testing.T) {
	f := setup(t)
	if err := f.s.SetEmailPairing(false, Shell); err != nil {
		t.Fatal(err)
	}
	dev := identity(t)
	p := f.dialEmailPair(dev, dev.Fingerprint())
	if p.c == nil {
		t.Fatalf("refused before the request: %v", <-p.refused)
	}
	p.send(t, emailRequest("phone"))
	if got := p.reply(); got != "" {
		t.Errorf("answered %q, want the connection closed", got)
	}
	<-p.done
	if list, _ := f.s.List(); len(list) != 0 {
		t.Errorf("listed %+v with email pairing off", list)
	}
}

// The host admits the key the relay stated and no other.
func TestAStatementForAnotherKeyIsRefused(t *testing.T) {
	f := setup(t)
	dev, other := identity(t), identity(t)
	p := f.dialEmailPair(dev, other.Fingerprint())
	var r *secure.Refusal
	if err := <-p.refused; !errors.As(err, &r) || r.Reason != secure.ReasonStated {
		t.Fatalf("refused with %v, want %q", err, secure.ReasonStated)
	}
	<-p.done
	if list, _ := f.s.List(); len(list) != 0 {
		t.Errorf("listed %+v", list)
	}
}

// A device with a pin for this machine asks whether the key it pinned is
// still listed. While it is, the host says so and adds nothing; once the
// device has been revoked, the host says it is not, and the device pairs
// again.
func TestAnEmailDeviceLearnsWhetherItsOldKeyIsStillListed(t *testing.T) {
	f := setup(t)
	old := identity(t)
	p := f.dialEmailPair(old, old.Fingerprint())
	p.send(t, emailRequest("phone"))
	if p.reply() != "pending" || p.reply() != "verified" {
		t.Fatal("the first pairing did not finish")
	}
	oldFP := old.Fingerprint()
	asked := `{"listed":"` + b64.EncodeToString(oldFP[:]) + `"}`

	again := identity(t)
	p = f.dialEmailPair(again, again.Fingerprint())
	p.send(t, asked)
	if got := string(p.message()["listed"]); got != "true" {
		t.Fatalf("while listed, answered %q, want true", got)
	}
	if got := p.reply(); got != "" {
		t.Fatalf("then %q, want the connection closed", got)
	}
	if list, _ := f.s.List(); len(list) != 1 {
		t.Fatalf("listed %d devices, want the first alone", len(list))
	}

	list, _ := f.s.List()
	if _, err := f.s.Revoke(list[0].ID, Shell); err != nil {
		t.Fatal(err)
	}
	p = f.dialEmailPair(again, again.Fingerprint())
	p.send(t, asked)
	if got := string(p.message()["listed"]); got != "false" {
		t.Fatalf("once revoked, answered %q, want false", got)
	}
	p.send(t, emailRequest("phone"))
	if p.reply() != "pending" || p.reply() != "verified" {
		t.Fatal("pairing again after the revoke did not finish")
	}
	if list, _ := f.s.List(); len(list) != 1 || list[0].Fingerprint == b64.EncodeToString(oldFP[:]) {
		t.Fatalf("listed %+v, want the new key alone", list)
	}
}

// A machine with a full device list tells a device pairing by email why it
// was not added, and adds nothing.
func TestAFullMachineTellsAnEmailDeviceWhy(t *testing.T) {
	f := setup(t)
	for i := range maxDevices {
		f.added(fmt.Sprint("id", i), proto.RoleWatch, Shell, Shell)
	}
	dev := identity(t)
	p := f.dialEmailPair(dev, dev.Fingerprint())
	p.send(t, emailRequest("phone"))
	if got := string(p.message()["refused"]); got != `{"reason":"full"}` {
		t.Fatalf("answered %q, want a refusal because the list is full", got)
	}
	if list, _ := f.s.List(); len(list) != maxDevices {
		t.Errorf("listed %d devices", len(list))
	}
}

// A pairing by email asks for no secret: one that sends a link's secret is
// not taken this way.
func TestAnEmailPairingWithASecretIsRefused(t *testing.T) {
	f := setup(t)
	dev := identity(t)
	p := f.dialEmailPair(dev, dev.Fingerprint())
	p.send(t, request("c2VjcmV0", "phone"))
	if got := p.reply(); got != "" {
		t.Errorf("answered %q", got)
	}
	if list, _ := f.s.List(); len(list) != 0 {
		t.Errorf("listed %+v", list)
	}
}

// Only this computer turns email pairing on. An Owner device may turn it off;
// a Watch device may do neither. Each change is kept, audited and sent to the
// relay.
func TestOnlyThisComputerTurnsEmailPairingOn(t *testing.T) {
	f := setup(t)
	_, owner := f.device("laptop", proto.RoleOwner)
	_, watch := f.device("phone", proto.RoleWatch)

	if err := f.s.SetEmailPairing(false, watch); !errors.Is(err, ErrNotAllowed) {
		t.Errorf("a Watch device turning it off: %v, want ErrNotAllowed", err)
	}
	if err := f.s.SetEmailPairing(false, owner); err != nil {
		t.Fatalf("an Owner device turning it off: %v", err)
	}
	if f.s.EmailPairing() {
		t.Fatal("still on")
	}
	for _, by := range []string{owner, watch} {
		if err := f.s.SetEmailPairing(true, by); !errors.Is(err, ErrLocalOnly) {
			t.Errorf("device %s turning it on: %v, want ErrLocalOnly", by, err)
		}
	}
	if f.s.EmailPairing() {
		t.Fatal("turned on by a device")
	}
	f.relay.mu.Lock()
	told := f.relay.emailChanges
	f.relay.mu.Unlock()
	if told != 1 {
		t.Errorf("the relay was told %d times, want 1", told)
	}

	// Kept across a restart, and turned on again here.
	f.s.Close()
	f.open(Options{Dir: f.dir, Machine: "build-01", Relay: f.relay})
	if f.s.EmailPairing() {
		t.Fatal("on again after a restart")
	}
	if err := f.s.SetEmailPairing(true, Shell); err != nil || !f.s.EmailPairing() {
		t.Fatalf("turning it on at this computer: %v", err)
	}
	entries, _ := f.s.audit.List(Filter{Action: ActionEmailPairing, Limit: 10})
	if len(entries) != 2 {
		t.Errorf("audited %+v, want the change off and the change on", entries)
	}
	refused, _ := f.s.audit.List(Filter{Action: ActionRefused, Limit: 10})
	outcomes := map[string]bool{}
	for _, e := range refused {
		if e.Target == ActionEmailPairing {
			outcomes[e.DeviceID+" "+e.Outcome] = true
		}
	}
	for _, want := range []string{watch + " not_owner", owner + " local_only", watch + " local_only"} {
		if !outcomes[want] {
			t.Errorf("no refusal audited for %q in %+v", want, refused)
		}
	}
}

// emailPaired pairs a device by email and returns its id.
func (f *fixture) emailPaired(dev *secure.Identity) string {
	f.t.Helper()
	p := f.dialEmailPair(dev, dev.Fingerprint())
	if p.c == nil {
		f.t.Fatalf("the pairing was refused: %v", <-p.refused)
	}
	p.send(f.t, emailRequest("phone"))
	if p.reply() != "pending" || p.reply() != "verified" {
		f.t.Fatal("not paired")
	}
	list, _ := f.s.List()
	for _, d := range list {
		if d.AddedBy == Email {
			return d.ID
		}
	}
	f.t.Fatal("not listed")
	return ""
}

// A device paired by email becomes an Owner only at this computer, with the
// fingerprint of the code compared there. No Owner device can raise it, with
// or without a passkey grant. Once it has been, it is like any other device.
func TestAnEmailPairedDeviceBecomesOwnerOnlyWithItsCodeComparedHere(t *testing.T) {
	f := setup(t)
	_, owner := f.device("laptop", proto.RoleOwner)
	dev := identity(t)
	id := f.emailPaired(dev)
	needs := func() bool {
		list, _ := f.s.List()
		for _, d := range list {
			if d.ID == id {
				return d.NeedsCode
			}
		}
		return false
	}
	if !needs() {
		t.Fatal("a device paired by email is not listed as needing its code compared")
	}

	if err := f.s.SetRole(id, proto.RoleOwner, owner, ""); !errors.Is(err, ErrOwnerAtComputer) {
		t.Errorf("an Owner device raising it: %v, want ErrOwnerAtComputer", err)
	}
	if _, err := f.s.newChallenge(nil, owner, methodSetRole, id, proto.RoleOwner); !errors.Is(err, ErrOwnerAtComputer) {
		t.Errorf("a passkey grant to raise it: %v, want ErrOwnerAtComputer", err)
	}
	other := identity(t).Fingerprint()
	for name, fp := range map[string]string{"no code": "", "another device's code": b64.EncodeToString(other[:])} {
		if err := f.s.SetRole(id, proto.RoleOwner, Shell, fp); !errors.Is(err, ErrCodeUnchecked) {
			t.Errorf("this computer with %s: %v, want ErrCodeUnchecked", name, err)
		}
	}
	if list, _ := f.s.List(); list[len(list)-1].Role != proto.RoleWatch {
		t.Fatal("raised without its code")
	}

	fp := dev.Fingerprint()
	if err := f.s.SetRole(id, proto.RoleOwner, Shell, b64.EncodeToString(fp[:])); err != nil {
		t.Fatalf("this computer with the device's code: %v", err)
	}
	if needs() {
		t.Error("still listed as needing its code compared")
	}
	if _, _, role, err := f.connect(dev); err != nil || role != proto.RoleOwner {
		t.Fatalf("connecting afterwards: role %q, %v", role, err)
	}
	// Compared once, it is lowered and raised as any other device is.
	if err := f.s.SetRole(id, proto.RoleWatch, owner, ""); err != nil {
		t.Fatal(err)
	}
	if err := f.s.SetRole(id, proto.RoleOwner, owner, ""); err != nil {
		t.Errorf("an Owner device raising it again: %v", err)
	}
}

// A device paired by email is listed as such until the person at this
// computer confirms it with the fingerprint of the code compared there. It
// stays Watch, and no Owner device can confirm it.
func TestAnEmailPairedDeviceIsConfirmedOnlyWithItsCodeComparedHere(t *testing.T) {
	f := setup(t)
	_, owner := f.device("laptop", proto.RoleOwner)
	dev := identity(t)
	id := f.emailPaired(dev)
	listed := func() Info {
		list, _ := f.s.List()
		for _, d := range list {
			if d.ID == id {
				return d
			}
		}
		t.Fatal("not listed")
		return Info{}
	}
	fp := dev.Fingerprint()
	code := b64.EncodeToString(fp[:])
	if err := f.s.Confirm(id, owner, code); !errors.Is(err, ErrConfirmAtComputer) {
		t.Errorf("an Owner device confirming it: %v, want ErrConfirmAtComputer", err)
	}
	other := identity(t).Fingerprint()
	if err := f.s.Confirm(id, Shell, b64.EncodeToString(other[:])); !errors.Is(err, ErrCodeUnchecked) {
		t.Errorf("this computer with another device's code: %v, want ErrCodeUnchecked", err)
	}
	if !listed().NeedsCode {
		t.Fatal("confirmed without its code")
	}
	if err := f.s.Confirm(id, Shell, code); err != nil {
		t.Fatalf("this computer with the device's code: %v", err)
	}
	if d := listed(); d.NeedsCode || d.Role != proto.RoleWatch {
		t.Errorf("after confirming: needs code %v, role %s; want confirmed and Watch", d.NeedsCode, d.Role)
	}
	if err := f.s.Confirm(id, Shell, code); err != nil {
		t.Errorf("confirming again: %v", err)
	}
}
