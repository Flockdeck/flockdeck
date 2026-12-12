package trust

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/secure"
)

type fakeDesktops struct {
	removed   []string
	local     bool
	confirmed []string
}

func (f *fakeDesktops) Desktops(context.Context) ([]Desktop, error) {
	return []Desktop{{ID: "me", Name: "Desk", Self: true}}, nil
}
func (f *fakeDesktops) Find(_ context.Context, ref string) (Desktop, error) {
	if ref != "" && ref != "me" {
		return Desktop{}, errors.New("no such desktop")
	}
	return Desktop{ID: "me", Name: "Desk", Self: true}, nil
}
func (f *fakeDesktops) Remove(ctx context.Context, id string) (bool, error) {
	f.removed, f.local = append(f.removed, id), IsLocal(ctx)
	return true, nil
}

func (f *fakeDesktops) Deletable(context.Context) (Deletable, error) {
	return Deletable{Email: "j***@example.com", Desktops: 2}, nil
}
func (f *fakeDesktops) DeleteAccount(_ context.Context, confirm string) (int, error) {
	f.confirmed = append(f.confirmed, confirm)
	return 2, nil
}
func (f *fakeDesktops) JoinCode(ctx context.Context) (string, time.Time, error) {
	f.local = IsLocal(ctx)
	return "ABCD-EFGH", time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC), nil
}

// Remove without yes names what it would remove, so the command can ask; with
// yes it removes, as this computer. A command holding host.lock has no relay
// to ask.
func TestDesktopCommands(t *testing.T) {
	f := &fakeDesktops{}
	c := &Control{Desktops: f}
	ctx := context.Background()
	r, err := c.Do(ctx, "desktops", Request{})
	if err != nil || len(r.Desktops) != 1 || r.Desktops[0].Name != "Desk" {
		t.Fatal(r, err)
	}
	r, err = c.Do(ctx, "remove", Request{})
	if err != nil || len(r.Desktops) != 1 || !r.Desktops[0].Self || f.removed != nil {
		t.Fatal(r, err, f.removed)
	}
	r, err = c.Do(ctx, "remove", Request{ID: "me", Yes: true})
	if err != nil || !r.Left || len(f.removed) != 1 || !f.local {
		t.Fatal(r, err, f.removed, f.local)
	}
	// A join code is made as this computer, which only the commands are.
	f.local = false
	r, err = c.Do(ctx, "join-code", Request{PID: 7})
	if err != nil || r.JoinCode == nil || r.JoinCode.Code != "ABCD-EFGH" || !f.local {
		t.Fatal(r, err, f.local)
	}
	// Not where a session, or a device watching one, could read it.
	c.InTerminal = func(pid int) bool { return pid == 7 }
	if _, err := c.Do(ctx, "join-code", Request{PID: 7}); !errors.Is(err, ErrCodeInTerminal) {
		t.Fatal(err)
	}
	if _, err := c.Do(ctx, "join-code", Request{}); !errors.Is(err, ErrCodeInTerminal) {
		t.Fatal("a command that did not say who it is:", err)
	}
	for _, op := range []string{"desktops", "remove", "delete-account", "join-code"} {
		if _, err := (&Control{}).Do(ctx, op, Request{Yes: true}); !errors.Is(err, ErrNoHost) {
			t.Error(op, err)
		}
	}
}

// delete-account without yes says what would go and deletes nothing; with yes
// it passes on what the person typed.
func TestDeleteAccountCommand(t *testing.T) {
	f := &fakeDesktops{}
	c := &Control{Desktops: f}
	ctx := context.Background()
	r, err := c.Do(ctx, "delete-account", Request{})
	if err != nil || r.Deletable == nil || r.Deletable.Desktops != 2 || f.confirmed != nil {
		t.Fatal(r, err, f.confirmed)
	}
	r, err = c.Do(ctx, "delete-account", Request{Yes: true, Confirm: "delete"})
	if err != nil || r.Deleted != 2 || len(f.confirmed) != 1 || f.confirmed[0] != "delete" {
		t.Fatal(r, err, f.confirmed)
	}
}

type fakeRemote struct{}

func (fakeRemote) Enable(context.Context, EnableOptions) (string, error) { return "", nil }
func (fakeRemote) Disable(context.Context) error                         { return nil }
func (fakeRemote) Status() RemoteStatus {
	return RemoteStatus{Enabled: true, ClientOrigin: "https://a"}
}

// A pairing link is a secret for whoever reads it first, so it is never
// printed for a command whose process is unknown or runs in one of the IDE's
// terminals, where a session could read it.
func TestAPairingLinkIsNotGivenToAnIDETerminal(t *testing.T) {
	f := setup(t)
	const inTerminal = 7
	c := &Control{
		Store: f.s, Remote: fakeRemote{},
		Identity:   func() (*secure.Identity, error) { return f.id, nil },
		InTerminal: func(pid int) bool { return pid == inTerminal },
	}
	ctx := context.Background()
	for _, pid := range []int{0, -1, inTerminal} {
		if r, err := c.Do(ctx, "pair", Request{PID: pid}); !errors.Is(err, ErrLinkInTerminal) || r.Link != nil {
			t.Errorf("pid %d: link %v, %v", pid, r.Link, err)
		}
	}
	if r, err := c.Do(ctx, "pair", Request{PID: inTerminal + 1}); err != nil || r.Link == nil {
		t.Errorf("a console's pid: link %v, %v", r.Link, err)
	}
}

// Pairing by email is turned on only by a command whose process is known and
// runs outside the IDE's terminals, and a refusal is audited. Turning it off
// needs neither.
func TestEmailPairingIsNotTurnedOnFromAnIDETerminal(t *testing.T) {
	f := setup(t)
	const inTerminal = 7
	c := &Control{
		Store: f.s, Remote: fakeRemote{},
		Identity:   func() (*secure.Identity, error) { return f.id, nil },
		InTerminal: func(pid int) bool { return pid == inTerminal },
	}
	ctx := context.Background()
	if _, err := c.Do(ctx, "email-pairing", Request{EmailPairing: "off"}); err != nil || f.s.EmailPairing() {
		t.Fatalf("turning it off: %v", err)
	}
	for _, pid := range []int{0, -1, inTerminal} {
		if _, err := c.Do(ctx, "email-pairing", Request{EmailPairing: "on", PID: pid}); !errors.Is(err, ErrEmailOnInTerminal) || f.s.EmailPairing() {
			t.Errorf("pid %d: %v, on %v", pid, err, f.s.EmailPairing())
		}
	}
	refused, _ := f.s.audit.List(Filter{Action: ActionRefused, Limit: 10})
	if len(refused) == 0 || refused[0].Target != ActionEmailPairing || refused[0].Outcome != "ide_terminal" {
		t.Errorf("audited %+v, want the refusal", refused)
	}
	if _, err := c.Do(ctx, "email-pairing", Request{EmailPairing: "on", PID: inTerminal + 1}); err != nil || !f.s.EmailPairing() {
		t.Errorf("a console's pid: %v", err)
	}
}
