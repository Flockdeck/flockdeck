package account

import (
	"context"
	"errors"
	"io"
	"log"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/internal/qrcode"
	"github.com/jmwri/flockdeck/ide/internal/trust"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/testiso"
)

func TestMain(m *testing.M) { os.Exit(testiso.Main(m)) }

type fake struct {
	Tunnel
	off      bool
	enabled  string
	join     string
	disabled chan struct{}
	billing  error
	// asksEmail makes Enable start a registration that waits on an email.
	asksEmail bool
	verify    *trust.Verify
}

func (f *fake) Status() trust.RemoteStatus {
	return trust.RemoteStatus{Enabled: !f.off, Relay: "https://one", ClientOrigin: "https://app.example", Verify: f.verify}
}

// While remote access is on, the state carries the remote page's address as
// a QR code, for a phone to scan.
func TestTheRemotePageIsAQRCodeWhileOn(t *testing.T) {
	f := &fake{}
	o := Options{Tunnel: f, Local: func(context.Context) bool { return true }}
	want, _ := qrcode.Rows("https://app.example")
	if st := state(context.Background(), o); strings.Join(st.ClientQR, "") != strings.Join(want, "") || len(want) == 0 {
		t.Fatal(st.ClientQR)
	}
	f.off = true
	if st := state(context.Background(), o); st.ClientQR != nil {
		t.Fatal("a code while off:", st.ClientQR)
	}
}

// The state names the default relay, chosen or not, so Settings can say it
// and go back to it.
func TestTheStateNamesTheDefaultRelay(t *testing.T) {
	o := Options{Tunnel: &fake{}, DefaultRelay: "https://default", Local: func(context.Context) bool { return true }}
	if st := state(context.Background(), o); st.DefaultRelay != "https://default" || st.Relay != "https://one" {
		t.Fatalf("relay %q, default %q", st.Relay, st.DefaultRelay)
	}
}

func (f *fake) Enable(_ context.Context, o trust.EnableOptions) (string, error) {
	f.enabled, f.join = o.Relay, o.Join+"/"+o.Invite
	if f.asksEmail && f.verify == nil {
		f.verify = &trust.Verify{URL: "https://one/auth/verify#fdv_poll", MatchCode: "ABCD-1234"}
	}
	return "", nil
}

// Turning remote access on is done at this computer, so the relay's page for
// the email opens in its browser then, rather than waiting for a click on
// the link in the steps. It opens once, when the wait starts: turning it on
// again while it waits, or on a relay that asks for no email, opens nothing.
func TestTurningOnOpensTheRelaysPageForTheEmail(t *testing.T) {
	var opened []string
	f := &fake{off: true}
	h := handlers(Options{
		Tunnel: f, Local: func(context.Context) bool { return true },
		Record:  func(context.Context, string, string) {},
		OpenURL: func(url string) error { opened = append(opened, url); return nil },
	})
	on := func() {
		if _, err := h.set(context.Background(), nil, proto.RemoteSetParams{Enabled: true}); err != nil {
			t.Fatal(err)
		}
	}

	on()
	if len(opened) != 0 {
		t.Fatalf("a relay that asks for no email opened %v", opened)
	}
	f.asksEmail = true
	on()
	on()

	if strings.Join(opened, ",") != "https://one/auth/verify#fdv_poll" {
		t.Errorf("opened %v, want the relay's page once", opened)
	}
}
func (f *fake) Disable(context.Context) error {
	close(f.disabled)
	return nil
}
func (f *fake) Retry() {}

func (f *fake) BillingLink(context.Context) (string, time.Time, error) {
	return "https://billing.example/start?t=secret", time.Date(2026, 12, 10, 6, 10, 0, 0, time.UTC), f.billing
}

func (f *fake) Details(context.Context) (Info, error) {
	return Info{}, ErrNotRegistered
}

func TestOnlyTheMachineTurnsRemoteOn(t *testing.T) {
	replyFirst = time.Millisecond
	f := &fake{disabled: make(chan struct{})}
	local := false
	var recorded []string
	h := handlers(Options{
		Tunnel: f, Local: func(context.Context) bool { return local },
		Record: func(_ context.Context, action, _ string) { recorded = append(recorded, action) },
		Log:    log.New(io.Discard, "", 0),
	})
	ctx := context.Background()
	if _, err := h.set(ctx, nil, proto.RemoteSetParams{Enabled: true, Relay: "https://other"}); err == nil || f.enabled != "" {
		t.Fatal("a device pointed the host at another relay", err)
	}
	st, err := h.set(ctx, nil, proto.RemoteSetParams{})
	if err != nil || st.Enabled {
		t.Fatal(st, err)
	}
	select {
	case <-f.disabled:
	case <-time.After(5 * time.Second):
		t.Fatal("remote access stayed on")
	}
	local = true
	if _, err := h.set(ctx, nil, proto.RemoteSetParams{Enabled: true, Relay: "https://other", Join: "j1", Invite: "i1"}); err != nil || f.enabled != "https://other" || f.join != "j1/i1" {
		t.Fatal(err)
	}
	if strings.Join(recorded, ",") != "remote off,remote on" {
		t.Errorf("recorded %v", recorded)
	}
}

// The link is a credential: at this computer the host opens it and the page
// never has it, and the audit says one was made and not what it was. A relay
// with no billing is told apart by its code, which the page acts on.
func TestBillingLink(t *testing.T) {
	const link, expires = "https://billing.example/start?t=secret", "2026-12-10T06:10:00Z"
	var recorded, opened []string
	var openErr error
	local := true
	f := &fake{}
	h := handlers(Options{
		Tunnel: f, Local: func(context.Context) bool { return local },
		Record:  func(_ context.Context, action, target string) { recorded = append(recorded, action+":"+target) },
		OpenURL: func(url string) error { opened = append(opened, url); return openErr },
	})
	ask := func(open bool) (proto.BillingLink, error) {
		return h.billingLink(context.Background(), nil, proto.BillingLinkParams{Open: open})
	}

	got, err := ask(true)
	if err != nil || got != (proto.BillingLink{Opened: true, ExpiresAt: expires}) || strings.Join(opened, ",") != link {
		t.Fatal(got, err, opened)
	}
	// A device elsewhere is given the link, whatever it asks.
	local, opened = false, nil
	if got, err := ask(true); err != nil || got != (proto.BillingLink{URL: link, ExpiresAt: expires}) || opened != nil {
		t.Fatal(got, err, opened)
	}
	local = true
	if got, err := ask(false); err != nil || got.URL != link || opened != nil {
		t.Fatal(got, err, opened)
	}
	openErr = errors.New("exec: " + link + ": failed")
	if got, err := ask(true); err == nil || strings.Contains(err.Error(), "secret") || got.URL != "" {
		t.Fatal(got, err)
	}
	if strings.Join(recorded, ",") != strings.Repeat("billing link:,", 3)+"billing link:" {
		t.Errorf("recorded %v", recorded)
	}

	recorded, f.billing = nil, ErrBillingUnsupported
	var coded *proto.Error
	if _, err := ask(true); !errors.As(err, &coded) || coded.Code != proto.CodeNotFound || recorded != nil {
		t.Fatal(err, recorded)
	}
	// Its words are the ones Settings shows for it.
	if got := ErrBillingUnsupported.Error(); got != "Billing is not available on this Flockdeck Remote service." {
		t.Errorf("a relay with no billing is said to be %q", got)
	}
}

// desktops is a relay account as the tunnel sees it, keeping what was asked of
// it in order.
type desktops struct {
	fake
	list    []Desktop
	cascade []string
	calls   []string
	joinErr error
	left    chan struct{} // closed by Unregister, when set
	info    Info
	delErr  error
}

func (d *desktops) Desktops(context.Context) ([]Desktop, error) { return d.list, nil }
func (d *desktops) RemoveDesktop(_ context.Context, id string, cascade []string) error {
	d.cascade = cascade
	d.calls = append(d.calls, "remove "+id)
	return nil
}
func (d *desktops) Unregister(context.Context) error {
	d.calls = append(d.calls, "unregister")
	if d.left != nil {
		close(d.left)
	}
	return nil
}
func (d *desktops) Details(context.Context) (Info, error) { return d.info, nil }
func (d *desktops) DeleteAccount(context.Context) (int, error) {
	d.calls = append(d.calls, "delete account")
	return len(d.list), d.delErr
}
func (d *desktops) JoinCode(context.Context) (string, time.Time, error) {
	return "ABCD-EFGH", time.Date(2026, 12, 10, 21, 0, 0, 0, time.UTC), d.joinErr
}

func newDesktops() (*desktops, *Service, *[]string) {
	d := &desktops{list: []Desktop{{ID: "me", Name: "Desk", Self: true}, {ID: "lab", Name: "Lab"}}}
	var recorded []string
	s := New(Options{
		Tunnel: d, Local: func(context.Context) bool { return true },
		Record:     func(_ context.Context, action, target string) { recorded = append(recorded, action+":"+target) },
		Disconnect: func(context.Context) { d.calls = append(d.calls, "disconnect") },
		Log:        log.New(io.Discard, "", 0),
	})
	return d, s, &recorded
}

// The relay removes every desktop a removed one added unless it is told
// otherwise, so the core always names none.
func TestRemovingAnotherDesktopTakesOnlyThatOne(t *testing.T) {
	d, s, recorded := newDesktops()
	left, err := s.RemoveDesktop(context.Background(), "lab", true)
	if err != nil || left {
		t.Fatal(left, err)
	}
	if d.cascade == nil || len(d.cascade) != 0 {
		t.Fatalf("cascade %#v, want an empty list", d.cascade)
	}
	if strings.Join(d.calls, ",") != "remove lab" || strings.Join(*recorded, ",") != "remove desktop:Lab" {
		t.Fatal(d.calls, *recorded)
	}
	var coded *proto.Error
	if _, err := s.RemoveDesktop(context.Background(), "ghost", true); !errors.As(err, &coded) || coded.Code != proto.CodeNotFound {
		t.Fatal("an unknown desktop:", err)
	}
}

// This computer leaves through its own route, which never cascades, after its
// devices are disconnected while the relay can still be told.
func TestRemovingThisComputerAtTheMachine(t *testing.T) {
	d, s, _ := newDesktops()
	left, err := s.RemoveDesktop(context.Background(), "me", true)
	if err != nil || !left {
		t.Fatal(left, err)
	}
	if strings.Join(d.calls, ",") != "disconnect,unregister" {
		t.Fatal(d.calls)
	}
}

// A device that removes this computer is answered before its connection, which
// goes through the relay, is closed.
func TestRemovingThisComputerFromADeviceAnswersFirst(t *testing.T) {
	replyFirst = 20 * time.Millisecond
	d, s, _ := newDesktops()
	d.left = make(chan struct{})
	var mu sync.Mutex
	s.o.Disconnect = func(context.Context) { mu.Lock(); d.calls = append(d.calls, "disconnect"); mu.Unlock() }
	left, err := s.RemoveDesktop(context.Background(), "me", false)
	mu.Lock()
	before := len(d.calls)
	mu.Unlock()
	if err != nil || !left || before != 0 {
		t.Fatal("the device was not answered first:", left, err, before)
	}
	select {
	case <-d.left:
	case <-time.After(5 * time.Second):
		t.Fatal("this computer stayed on the account")
	}
	mu.Lock()
	defer mu.Unlock()
	if strings.Join(d.calls, ",") != "disconnect,unregister" {
		t.Fatal(d.calls)
	}
}

// Before remote access was ever on there is no account to ask.
func TestDesktopsNeedARegisteredComputer(t *testing.T) {
	d, s, _ := newDesktops()
	d.joinErr = ErrNotRegistered
	var coded *proto.Error
	if _, _, err := s.JoinCode(context.Background(), true); !errors.As(err, &coded) || coded.Code != proto.CodeConflict {
		t.Fatal(err)
	}
	d.joinErr = nil
	code, expires, err := s.JoinCode(context.Background(), true)
	if err != nil || code != "ABCD-EFGH" || !expires.Equal(time.Date(2026, 12, 10, 21, 0, 0, 0, time.UTC)) {
		t.Fatal(code, expires, err)
	}
}

// A device through the relay may take its own desktop off the account, but
// may not take another off, make a code that adds one or delete the account:
// what changes the account beyond the computer it reached stays at a computer
// on it, so a lost or stolen device cannot.
func TestADeviceChangesOnlyTheDesktopItReached(t *testing.T) {
	d, s, recorded := newDesktops()
	var coded *proto.Error
	if _, err := s.RemoveDesktop(context.Background(), "lab", false); !errors.As(err, &coded) || coded.Code != proto.CodeForbidden || d.calls != nil {
		t.Fatal("a device removed another desktop:", err, d.calls)
	}
	if code, _, err := s.JoinCode(context.Background(), false); !errors.As(err, &coded) || coded.Code != proto.CodeForbidden || code != "" {
		t.Fatal("a device made a join code:", code, err)
	}
	if _, err := s.DeleteAccount(context.Background(), "delete", false); !errors.As(err, &coded) || coded.Code != proto.CodeForbidden || d.calls != nil || *recorded != nil {
		t.Fatal("a device deleted the account:", err, d.calls, *recorded)
	}
}

// The command names a desktop by id or name, and no name is this computer. A
// name two desktops share is refused rather than guessed.
func TestRemoveDesktopByNameOrNothing(t *testing.T) {
	d, s, _ := newDesktops()
	d.list = append(d.list, Desktop{ID: "lab2", Name: "lab"})
	if _, err := s.RemoveDesktop(context.Background(), "desk", true); err != nil || strings.Join(d.calls, ",") != "disconnect,unregister" {
		t.Fatal(err, d.calls)
	}
	d.calls = nil
	if left, err := s.RemoveDesktop(context.Background(), "", true); err != nil || !left {
		t.Fatal(left, err)
	}
	d.calls = nil
	var coded *proto.Error
	if _, err := s.RemoveDesktop(context.Background(), "Lab", true); !errors.As(err, &coded) || coded.Code != proto.CodeConflict || d.calls != nil {
		t.Fatal(err, d.calls)
	}
}

// The account goes only on the typed word, and a subscribed one is refused
// before any device is disconnected, with what to do instead.
func TestDeletingTheAccount(t *testing.T) {
	d, s, recorded := newDesktops()
	var coded *proto.Error
	for _, typed := range []string{"", "yes", "Delete"} {
		if _, err := s.DeleteAccount(context.Background(), typed, true); !errors.As(err, &coded) || coded.Code != proto.CodeInvalid {
			t.Fatalf("typed %q: %v", typed, err)
		}
	}
	d.info.Subscribed = true
	if _, err := s.DeleteAccount(context.Background(), "delete", true); !errors.As(err, &coded) || coded.Code != proto.CodeConflict || !strings.Contains(coded.Message, "Cancel it from Billing first") {
		t.Fatal(err)
	}
	if d.calls != nil || *recorded != nil {
		t.Fatal("something happened before the refusal:", d.calls, *recorded)
	}
	d.info.Subscribed = false
	n, err := s.DeleteAccount(context.Background(), " delete\n", true)
	if err != nil || n != 2 || strings.Join(d.calls, ",") != "delete account,disconnect" || strings.Join(*recorded, ",") != "delete account:" {
		t.Fatal(n, err, d.calls, *recorded)
	}
	// The relay can still refuse, if a subscription started since it was asked.
	// Then the devices keep their connections and the audit log has no delete.
	d.calls, d.delErr, *recorded = nil, ErrSubscribed, nil
	if _, err := s.DeleteAccount(context.Background(), "delete", true); !errors.As(err, &coded) || coded.Code != proto.CodeConflict {
		t.Fatal(err)
	}
	if strings.Join(d.calls, ",") != "delete account" || *recorded != nil {
		t.Fatal("a refused delete disconnected or was recorded:", d.calls, *recorded)
	}
}

// The methods that change the account take whether the call came from this
// computer from the connection, not from the caller: a device connected
// through the relay is refused them, and the relay is never asked.
func TestADeviceCannotChangeTheAccountThroughTheMethods(t *testing.T) {
	d, s, _ := newDesktops()
	local := false
	s.o.Local = func(context.Context) bool { return local }
	srv := api.New(api.Options{})
	registerDesktops(srv, s)
	c := apitest.Connect(t, srv, context.Background(), proto.RoleOwner)
	calls := map[string]any{
		"remote.joinCode":      proto.Empty{},
		"remote.deleteAccount": proto.DeleteAccountParams{Confirm: ConfirmDelete},
		"remote.removeDesktop": proto.RemoveDesktopParams{ID: "lab"},
	}
	for method, params := range calls {
		if e := c.Call(method, params, nil); e == nil || e.Code != proto.CodeForbidden {
			t.Errorf("%s from a device: %v", method, e)
		}
	}
	if len(d.calls) != 0 {
		t.Errorf("the relay was asked: %v", d.calls)
	}
	local = true
	var code proto.JoinCode
	if e := c.Call("remote.joinCode", proto.Empty{}, &code); e != nil {
		t.Errorf("a join code at this computer: %v", e)
	}
	// The code comes with its QR code, for a phone to carry it.
	if want, _ := qrcode.Rows(code.Code); code.Code == "" || strings.Join(code.QR, "") != strings.Join(want, "") {
		t.Errorf("join code QR: %+v", code)
	}
	if e := c.Call("remote.removeDesktop", proto.RemoveDesktopParams{ID: "lab"}, nil); e != nil || strings.Join(d.calls, ",") != "remove lab" {
		t.Errorf("removing a desktop at this computer: %v, %v", e, d.calls)
	}
}
