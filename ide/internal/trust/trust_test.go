package trust

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/diskroom"
	"github.com/jmwri/flockdeck/ide/internal/id"
	"github.com/jmwri/flockdeck/ide/internal/redact/redacttest"
	"github.com/jmwri/flockdeck/ide/internal/secure"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/store"
	"github.com/jmwri/flockdeck/internal/testiso"
)

func TestMain(m *testing.M) { os.Exit(testiso.Main(m)) }

type fakeRelay struct {
	mu           sync.Mutex
	rendezvous   string
	routes       []Route
	emailChanges int
}

func (r *fakeRelay) OpenRendezvous(_ context.Context, hash string, _ time.Duration) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rendezvous = hash
	return nil
}

func (r *fakeRelay) CloseRendezvous(context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rendezvous = ""
	return nil
}

func (r *fakeRelay) EmailPairingChanged() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.emailChanges++
}

func (r *fakeRelay) SetRoutes(_ context.Context, routes []Route) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.routes = routes
	return nil
}

func (r *fakeRelay) state() (string, int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.rendezvous, len(r.routes)
}

type fixture struct {
	t     *testing.T
	dir   string
	s     *Store
	relay *fakeRelay
	id    *secure.Identity
	host  *secure.Host
}

func identity(t *testing.T) *secure.Identity {
	t.Helper()
	signer, err := secure.NewSigner(secure.NewSeed())
	if err != nil {
		t.Fatal(err)
	}
	id, err := secure.NewIdentity(secure.NewSeed(), signer)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func setup(t *testing.T, change ...func(*Options)) *fixture {
	t.Helper()
	f := &fixture{t: t, dir: t.TempDir(), relay: &fakeRelay{}, id: identity(t)}
	o := Options{Dir: f.dir, Machine: "build-01", Relay: f.relay}
	for _, c := range change {
		c(&o)
	}
	f.open(o)
	return f
}

func (f *fixture) open(o Options) {
	s := Open(o)
	f.s = s
	f.host = &secure.Host{Identity: f.id, Devices: s, Pairing: s.Pairing}
	f.t.Cleanup(s.Close)
}

// clock is a test clock that moves only when told.
type clock struct {
	mu sync.Mutex
	at time.Time
}

func newClock() *clock { return &clock{at: time.Now()} }

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	c.at = c.at.Add(d)
	c.mu.Unlock()
}

func pipe(t *testing.T) (net.Conn, net.Conn) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	d, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	h, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close(); h.Close() })
	return d, h
}

// secretOf is the secret in a link.
func secretOf(l Link) string { return strings.Split(l.URL, ".")[len(strings.Split(l.URL, "."))-2] }

func (f *fixture) link() Link {
	f.t.Helper()
	l, err := f.s.StartPairing(context.Background(), "https://app.example", f.id.Fingerprint(), Shell)
	if err != nil {
		f.t.Fatal(err)
	}
	return l
}

type pairing struct {
	dev  *secure.Identity
	c    *secure.Conn
	done chan struct{}
}

// dialPair opens a pairing connection and serves it.
func (f *fixture) dialPair() *pairing {
	f.t.Helper()
	return f.dialPairAs(identity(f.t))
}

// dialPairAs is dialPair for a device with the keys of dev.
func (f *fixture) dialPairAs(dev *secure.Identity) *pairing {
	f.t.Helper()
	p := &pairing{dev: dev, done: make(chan struct{})}
	d, h := pipe(f.t)
	go func() {
		defer close(p.done)
		conn, _, err := f.host.Accept(context.Background(), h)
		if err == nil {
			f.s.ServePairing(context.Background(), conn)
		}
	}()
	c, err := secure.DialPair(context.Background(), d, p.dev, f.id.Fingerprint(), secure.Timing{})
	if err != nil {
		f.t.Fatal(err)
	}
	p.c = c
	f.t.Cleanup(func() { c.Close() })
	return p
}

func (p *pairing) send(t *testing.T, msg string) {
	t.Helper()
	if err := p.c.Write(context.Background(), []byte(msg)); err != nil {
		t.Fatal(err)
	}
}

// reply is the next message's one key, or "" once the host has closed.
func (p *pairing) reply() string {
	for k := range p.message() {
		return k
	}
	return ""
}

// message is the next message, or nil once the host has closed.
func (p *pairing) message() map[string]json.RawMessage {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	b, err := p.c.Read(ctx)
	if err != nil {
		return nil
	}
	var m map[string]json.RawMessage
	_ = json.Unmarshal(b, &m)
	return m
}

func request(secret, name string) string {
	b, _ := json.Marshal(map[string]any{"pair": map[string]any{"secret": secret, "name": name}})
	return string(b)
}

// paired pairs a device and returns it, still pending.
func (f *fixture) paired(name string) (*pairing, Pending) {
	f.t.Helper()
	l := f.link()
	p := f.dialPair()
	p.send(f.t, request(secretOf(l), name))
	if got := p.reply(); got != "pending" {
		f.t.Fatalf("answered %q", got)
	}
	pending, err := f.s.PendingDevices(f.id.Public())
	if err != nil || len(pending) != 1 {
		f.t.Fatal(pending, err)
	}
	return p, pending[0]
}

// device pairs, verifies and gives a role.
func (f *fixture) device(name string, role proto.Role) (*secure.Identity, string) {
	f.t.Helper()
	p, d := f.paired(name)
	if _, err := f.s.Verify(context.Background(), d.Fingerprint, true, Shell); err != nil {
		f.t.Fatal(err)
	}
	if err := f.s.SetRole(d.ID, role, Shell, ""); err != nil {
		f.t.Fatal(err)
	}
	return p.dev, d.ID
}

// connect dials flockdeck/1 and returns both ends.
func (f *fixture) connect(dev *secure.Identity) (device, host *secure.Conn, role proto.Role, err error) {
	d, h := pipe(f.t)
	type accepted struct {
		c   *secure.Conn
		err error
	}
	ch := make(chan accepted, 1)
	go func() {
		c, _, err := f.host.Accept(context.Background(), h)
		if err != nil {
			f.s.Refused(err)
		}
		ch <- accepted{c, err}
	}()
	device, role, err = secure.Dial(context.Background(), d, dev, f.id.Public(), secure.Timing{})
	a := <-ch
	if device != nil {
		f.t.Cleanup(func() { device.Close() })
	}
	return device, a.c, role, err
}

func gone(c *secure.Conn) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, err := c.Read(ctx)
	return err != nil && ctx.Err() == nil
}

func TestPairVerifyConnectRevoke(t *testing.T) {
	f := setup(t)
	p, d := f.paired("Work laptop")
	if _, routes := f.relay.state(); routes != 1 {
		t.Fatal("no route")
	}
	if want := secure.SafetyCode(f.id.Public(), p.dev.Public()); d.SafetyCode != want {
		t.Fatal("safety code")
	}
	if _, _, _, err := f.connect(p.dev); !errors.Is(err, secure.ErrPending) {
		t.Fatal("pending device:", err)
	}
	if _, err := f.s.Verify(context.Background(), "not it", true, Shell); !errors.Is(err, ErrChanged) {
		t.Fatal(err)
	}
	if _, err := f.s.Verify(context.Background(), d.Fingerprint, true, Shell); err != nil {
		t.Fatal(err)
	}
	if got := p.reply(); got != "verified" {
		t.Fatalf("answered %q", got)
	}
	dc, hc, role, err := f.connect(p.dev)
	if err != nil || role != proto.RoleWatch {
		t.Fatal(role, err)
	}
	if _, err := f.s.Revoke(d.ID, Shell); err != nil {
		t.Fatal(err)
	}
	if !gone(dc) {
		t.Fatal("the live connection survived a revoke")
	}
	if !gone(hc) {
		t.Fatal("the host end survived a revoke")
	}
	if _, routes := f.relay.state(); routes != 0 {
		t.Error("the route stayed")
	}
	if _, _, _, err := f.connect(p.dev); err == nil {
		t.Error("a revoked device connected")
	}
	entries, err := f.s.Audit().List(Filter{})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, e := range entries {
		seen[e.Action] = true
	}
	for _, a := range []string{ActionPairLink, ActionPair, ActionVerify, ActionConnect, ActionRevoke, ActionRefused} {
		if !seen[a] {
			t.Error("no audit line for", a)
		}
	}
	all, _ := f.s.Audit().Download()
	if strings.Contains(string(all), "token") {
		t.Error("a token in the log")
	}
}

func TestTheOpenLinksRendezvousIsWhatTheRelayWasGiven(t *testing.T) {
	f := setup(t)
	if _, _, open := f.s.Rendezvous(); open {
		t.Fatal("a rendezvous with no link")
	}
	f.link()
	hash, expires, open := f.s.Rendezvous()
	given, _ := f.relay.state()
	until, _ := f.s.Pairing()
	if !open || hash != given || !expires.Equal(until) {
		t.Fatalf("rendezvous %q until %v, the relay was given %q, the link ends %v", hash, expires, given, until)
	}
	f.paired("Work laptop")
	if _, _, open := f.s.Rendezvous(); open {
		t.Error("a used link's rendezvous is still reported")
	}
}

func TestWrongReusedAndExpiredSecret(t *testing.T) {
	f := setup(t)
	l := f.link()
	for range maxWrong {
		p := f.dialPair()
		p.send(t, request("AAAAAAAAAAAAAAAAAAAAAA", "x"))
		if got := p.reply(); got != "" {
			t.Fatalf("a wrong secret got %q", got)
		}
		<-p.done
	}
	if _, open := f.s.Pairing(); open {
		t.Fatal("five wrong secrets left the link open")
	}
	if r, _ := f.relay.state(); r != "" {
		t.Error("the rendezvous stayed")
	}

	// Two connections with the right secret at once.
	l = f.link()
	a, b := f.dialPair(), f.dialPair()
	var wg sync.WaitGroup
	got := make(chan string, 2)
	for _, p := range []*pairing{a, b} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = p.c.Write(context.Background(), []byte(request(secretOf(l), "twin")))
			got <- p.reply()
		}()
	}
	wg.Wait()
	if x, y := <-got, <-got; x+y != "pending" {
		t.Fatalf("answered %q and %q", x, y)
	}
	if _, open := f.s.Pairing(); open {
		t.Error("a used link is open")
	}

	clock := newClock()
	f = setup(t, func(o *Options) { o.Now = clock.Now })
	l = f.link()
	p := f.dialPair()
	clock.Advance(11 * time.Minute)
	_ = p.c.Write(context.Background(), []byte(request(secretOf(l), "late")))
	if got := p.reply(); got != "" {
		t.Fatalf("an expired link answered %q", got)
	}
}

func TestNewLinkRemovesPendingAndTimeoutAcrossRestart(t *testing.T) {
	f := setup(t)
	p, _ := f.paired("first")
	f.link()
	if list, _ := f.s.List(); len(list) != 0 {
		t.Fatal("the pending device stayed", list)
	}
	if !gone(p.c) {
		t.Error("its connection stayed")
	}

	clock := newClock()
	o := Options{Dir: t.TempDir(), Machine: "build-01", Relay: f.relay, Now: clock.Now}
	f.open(o)
	f.paired("second")
	f.s.mu.Lock()
	hash := f.s.data.Devices[0].RouteHash
	f.s.mu.Unlock()
	f.s.Close()
	f.open(o)
	if r := f.s.Routes(); len(r) != 1 || r[0].Hash != hash {
		t.Fatal("the route hash did not survive", r)
	}
	if list, _ := f.s.List(); len(list) != 1 || list[0].ExpiresAt.IsZero() {
		t.Fatal("expiresAt did not survive", list)
	}
	f.s.Close()
	clock.Advance(11 * time.Minute)
	f.open(o)
	if list, _ := f.s.List(); len(list) != 0 {
		t.Fatal("expired across a restart, still listed", list)
	}

	// And without a restart, on the timer. The pairing happens on the stopped
	// clock, so a slow machine cannot let it expire half way; moving the clock
	// on lets the next firing of the real timer find it expired.
	o.LinkTTL = 500 * time.Millisecond
	f.s.Close()
	f.open(o)
	f.s.SetRelay(f.relay)
	q, _ := f.paired("third")
	clock.Advance(time.Second)
	if !gone(q.c) {
		t.Error("connection open past expiry")
	}
	deadline := time.Now().Add(30 * time.Second)
	for list, _ := f.s.List(); len(list) != 0; list, _ = f.s.List() {
		if time.Now().After(deadline) {
			t.Fatal("did not time out")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestMismatch(t *testing.T) {
	f := setup(t)
	p, _ := f.paired("Work laptop")
	p.send(t, `{"abort":"mismatch"}`)
	if got := p.reply(); got != "refused" {
		t.Fatalf("answered %q", got)
	}
	<-p.done
	if list, _ := f.s.List(); len(list) != 0 {
		t.Fatal(list)
	}
}

func TestVerifyNoAndOtherCallers(t *testing.T) {
	f := setup(t)
	_, watch := f.device("watcher", proto.RoleWatch)
	p, d := f.paired("new")
	ctx := context.Background()
	if _, err := f.s.Verify(ctx, d.Fingerprint, true, watch); !errors.Is(err, ErrNotAllowed) {
		t.Fatal(err)
	}
	if _, err := f.s.Revoke(d.ID, watch); !errors.Is(err, ErrNotAllowed) {
		t.Fatal(err)
	}
	if _, err := f.s.Verify(ctx, d.Fingerprint, false, Shell); err != nil {
		t.Fatal(err)
	}
	if got := p.reply(); got != "refused" {
		t.Fatalf("answered %q", got)
	}
	if list, _ := f.s.List(); len(list) != 1 {
		t.Fatal(list)
	}
}

// blockSave puts a folder where the device list is saved, which a file cannot
// replace, so every save fails until it is taken away.
func (f *fixture) blockSave(t *testing.T) (unblock func()) {
	t.Helper()
	path := filepath.Join(f.dir, listFile)
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(path, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := os.RemoveAll(path); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, saved, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// A verify that cannot be saved leaves the notices as they were, the oldest
// included when the list is full, and the device still waiting. Refusing it
// then, which cannot be saved either, says so.
func TestAVerifyThatCannotBeSavedSaysSoAndChangesNoNotices(t *testing.T) {
	f := setup(t)
	_, d := f.paired("new")
	f.s.mu.Lock()
	for len(f.s.data.Notices) < maxNotices {
		f.s.data.Notices = append(f.s.data.Notices, Notice{ID: fmt.Sprint("filler", len(f.s.data.Notices)), Kind: NoticeVerified})
	}
	before := slices.Clone(f.s.data.Notices)
	f.s.mu.Unlock()
	unblock := f.blockSave(t)
	defer unblock()

	ctx := context.Background()
	if _, err := f.s.Verify(ctx, d.Fingerprint, true, Shell); err == nil {
		t.Fatal("a verify that was not saved succeeded")
	}
	f.s.mu.Lock()
	after := slices.Clone(f.s.data.Notices)
	f.s.mu.Unlock()
	if !slices.Equal(after, before) {
		t.Errorf("the notices changed: %d before, %d after, first %q then %q", len(before), len(after), before[0].ID, after[0].ID)
	}

	if _, err := f.s.Verify(ctx, d.Fingerprint, false, Shell); err == nil {
		t.Error("a refusal that was not saved succeeded")
	}
}

// added puts a verified device straight into the list.
func (f *fixture) added(id string, role proto.Role, addedBy, verifiedBy string) {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()
	now := time.Now().UTC()
	f.s.data.Devices = append(f.s.data.Devices, &device{ID: id, Name: id, Role: role, MLDSA: []byte(id),
		AddedAt: now, VerifiedAt: now, AddedBy: addedBy, VerifiedBy: verifiedBy, RouteID: id})
}

func TestRevokeCascades(t *testing.T) {
	f := setup(t)
	_, owner := f.device("owner", proto.RoleOwner)
	f.s.mu.Lock()
	f.s.findLocked(owner).FirstSeen = time.Now().UTC()
	f.s.mu.Unlock()
	f.added("child", proto.RoleOwner, owner, Shell)
	f.added("grandchild", proto.RoleWatch, Shell, "child")
	f.added("fromShell", proto.RoleWatch, Shell, Shell)
	if _, err := f.s.StartPairing(context.Background(), "https://app.example", f.id.Fingerprint(), Shell); err != nil {
		t.Fatal(err)
	}
	res, err := f.s.Revoke(owner, Shell)
	if err != nil {
		t.Fatal(err)
	}
	var removed, others []string
	for _, d := range res.Removed {
		removed = append(removed, d.Name)
	}
	for _, d := range res.Others {
		others = append(others, d.Name)
	}
	if strings.Join(removed, ",") != "owner,child,grandchild" || strings.Join(others, ",") != "fromShell" {
		t.Fatal(removed, others)
	}
	if _, open := f.s.Pairing(); open {
		t.Error("revoking an Owner left the link open")
	}
}

func TestDemotionCancelsTheOwnersLink(t *testing.T) {
	f := setup(t)
	_, owner := f.device("owner", proto.RoleOwner)
	if _, err := f.s.StartPairing(context.Background(), "https://app.example", f.id.Fingerprint(), owner); err != nil {
		t.Fatal(err)
	}
	if err := f.s.SetRole(owner, proto.RoleWatch, Shell, ""); err != nil {
		t.Fatal(err)
	}
	if _, open := f.s.Pairing(); open {
		t.Error("still open")
	}
}

// A revoke or role change landing anywhere in a connect leaves no connection
// with the old standing. Without -race it only samples a few orderings.
func TestRevokeAndRoleRaceAConnect(t *testing.T) {
	f := setup(t)
	for i := range 12 {
		dev, id := f.device("d", proto.RoleOwner)
		done := make(chan struct{})
		go func() {
			defer close(done)
			time.Sleep(time.Duration(i) * time.Millisecond)
			if i%2 == 0 {
				_, _ = f.s.Revoke(id, Shell)
			} else {
				_ = f.s.SetRole(id, proto.RoleWatch, Shell, "")
			}
		}()
		dc, _, role, err := f.connect(dev)
		<-done
		if err == nil && (i%2 == 0 || role == proto.RoleOwner) && !gone(dc) {
			t.Fatalf("round %d: a connection with role %q stayed", i, role)
		}
		_, _ = f.s.Revoke(id, Shell)
	}
}

func TestOutsideEditAndUnreadableList(t *testing.T) {
	f := setup(t)
	dev, id := f.device("kept", proto.RoleWatch)
	path := filepath.Join(f.dir, listFile)
	if err := os.WriteFile(path, []byte(`{"devices":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := f.connect(dev); err != nil {
		t.Fatal("an outside edit changed the running host:", err)
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), id) {
		t.Error("the edit was not overwritten")
	}

	f.s.Close()
	os.WriteFile(path, []byte("{broken"), 0o600)
	f.open(Options{Dir: f.dir, Relay: f.relay})
	if _, _, _, err := f.connect(dev); err == nil {
		t.Error("admitted from an unreadable list")
	}
	if _, err := f.s.StartPairing(context.Background(), "https://a", f.id.Fingerprint(), Shell); !errors.Is(err, ErrUnreadable) {
		t.Error(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "{broken" {
		t.Error("overwritten")
	}
}

func TestRevokeThatCannotBeSaved(t *testing.T) {
	f := setup(t)
	dev, id := f.device("d", proto.RoleOwner)
	path := filepath.Join(f.dir, listFile)
	// A folder in the list's place cannot be replaced by a file.
	os.Remove(path)
	if err := os.MkdirAll(filepath.Join(path, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Revoke(id, Shell); !errors.Is(err, ErrNotSaved) {
		t.Fatal(err)
	}
	if _, _, _, err := f.connect(dev); err == nil {
		t.Error("admitted after the revoke")
	}
}

// blockList puts a folder where the list is saved, which no save can replace,
// and returns what takes it away again.
func blockList(t *testing.T, dir string) (unblock func()) {
	t.Helper()
	path := filepath.Join(dir, listFile)
	os.Remove(path)
	if err := os.MkdirAll(filepath.Join(path, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := os.RemoveAll(path); err != nil {
			t.Fatal(err)
		}
	}
}

// A revoke the disk would not take is saved once it does, so a restart after
// that does not bring the device back.
func TestARevokeNotSavedIsSavedOnceTheDiskTakesIt(t *testing.T) {
	f := setup(t, func(o *Options) { o.RetryEvery = 10 * time.Millisecond })
	dev, id := f.device("stolen", proto.RoleOwner)
	unblock := blockList(t, f.dir)
	if _, err := f.s.Revoke(id, Shell); !errors.Is(err, ErrNotSaved) {
		t.Fatal(err)
	}
	unblock()
	path := filepath.Join(f.dir, listFile)
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		var saved listData
		if b, err := os.ReadFile(path); err == nil && json.Unmarshal(b, &saved) == nil && len(saved.Devices) == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the list was never saved again")
		}
	}
	f.s.Close()
	f.open(Options{Dir: f.dir, Relay: f.relay})
	if _, _, _, err := f.connect(dev); err == nil {
		t.Error("admitted after a restart")
	}
}

// Closing makes a last try at a list that could not be saved, before the next
// retry is due.
func TestCloseSavesAListNotSavedYet(t *testing.T) {
	f := setup(t, func(o *Options) { o.RetryEvery = time.Hour })
	_, id := f.device("phone", proto.RoleOwner)
	unblock := blockList(t, f.dir)
	if err := f.s.SetRole(id, proto.RoleWatch, Shell, ""); err == nil {
		t.Fatal("saved over a folder")
	}
	unblock()
	f.s.Close()
	f.open(Options{Dir: f.dir, Relay: f.relay})
	list, err := f.s.List()
	if err != nil || len(list) != 1 || list[0].Role != proto.RoleWatch {
		t.Fatalf("after a restart: %+v, %v", list, err)
	}
}

func TestHostileNames(t *testing.T) {
	for in, want := range map[string]string{
		"a\x1b[31mb\r\n": "a[31mb", "x‮y​z": "xyz", "  ": "Unnamed device", strings.Repeat("é", 90): strings.Repeat("é", 64),
	} {
		if got := CleanName(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
	f := setup(t)
	f.device("Same", proto.RoleWatch)
	_, id := f.device("Same", proto.RoleWatch)
	list, _ := f.s.List()
	if list[1].ID != id || list[1].Name != "Same 2" {
		t.Error(list[1].Name)
	}
}

func TestAuditCountsAndRotates(t *testing.T) {
	a := OpenAudit(t.TempDir(), nil, nil)
	for range 50 {
		a.Repeated(Entry{Action: ActionRefused, Outcome: "unknown_key"})
	}
	a.Close()
	got, err := a.List(Filter{})
	if err != nil || len(got) != 2 || got[0].Count != 49 {
		t.Fatal(got, err)
	}
	a.max = 300
	for range 20 {
		a.Write(Entry{Action: ActionRole, Outcome: OutcomeOK})
	}
	for _, p := range []string{a.Path(), a.Path() + ".1"} {
		if fi, err := os.Stat(p); err != nil || fi.Size() > 300 {
			t.Error(p, err)
		}
	}
	if _, err := os.Stat(a.Path() + ".2"); err == nil {
		t.Error("rotated twice")
	}
	if got, _ := a.List(Filter{Action: ActionRole, Limit: 3}); len(got) != 3 {
		t.Error(len(got))
	}
}

// A notice that a device is waiting to be verified lasts only while it waits:
// shown after it was verified or refused, it asks for something already done.
func TestAPendingNoticeLastsWhileTheDeviceWaits(t *testing.T) {
	f := setup(t)
	kinds := func() (k []string) {
		for _, n := range f.s.Notices() {
			k = append(k, n.Kind+":"+n.Device)
		}
		return k
	}
	_, yes := f.paired("yes")
	if got := kinds(); !slices.Equal(got, []string{"pending:yes"}) {
		t.Fatal(got)
	}
	if _, err := f.s.Verify(context.Background(), yes.Fingerprint, true, Shell); err != nil {
		t.Fatal(err)
	}
	if got := kinds(); !slices.Equal(got, []string{"verified:yes"}) {
		t.Fatal(got)
	}
	_, no := f.paired("no")
	if got := kinds(); !slices.Equal(got, []string{"verified:yes", "pending:no"}) {
		t.Fatal(got)
	}
	if _, err := f.s.Verify(context.Background(), no.Fingerprint, false, Shell); err != nil {
		t.Fatal(err)
	}
	if got := kinds(); !slices.Equal(got, []string{"verified:yes"}) {
		t.Fatal(got)
	}
	// A raised role leaves a notice too, and each is marked seen on its own.
	f.device("d", proto.RoleOwner)
	if got := kinds(); !slices.Equal(got, []string{"verified:yes", "verified:d", "role:d"}) {
		t.Fatal(got)
	}
	err := f.s.SeeNotices([]string{f.s.Notices()[0].ID})
	if n := f.s.Notices(); err != nil || !n[0].Seen || n[1].Seen {
		t.Fatal(err, n)
	}
}

// Keys the list does not hold cost the attacker nothing to make, so each must
// not earn a line of its own: they are counted as one cause (section 7).
func TestRefusedUnknownKeysShareOneLine(t *testing.T) {
	f := setup(t)
	for i := range 100 {
		f.s.Refused(&secure.Refusal{Reason: secure.ReasonUnknown, Claimed: []byte{byte(i), 1, 2, 3}})
	}
	lines, err := f.s.audit.List(Filter{Action: ActionRefused})
	if err != nil || len(lines) != 1 {
		t.Fatal(len(lines), err)
	}
}

// A pairing whose device cannot be saved kept the link used and the
// pending notice, which the next save wrote for a device that was never
// listed. Now neither stays, and the same link pairs once the list can be
// saved. The link is still single-use after that.
func TestAPairingThatCannotBeSavedLeavesTheLinkOpen(t *testing.T) {
	f := setup(t)
	l := f.link()
	path := filepath.Join(f.dir, listFile)
	os.Remove(path)
	// A folder in the list's place cannot be replaced by a file.
	if err := os.MkdirAll(filepath.Join(path, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	p := f.dialPair()
	p.send(t, request(secretOf(l), "phone"))
	if got := p.reply(); got != "" {
		t.Fatalf("answered %q", got)
	}
	<-p.done
	f.s.mu.Lock()
	notices := len(f.s.data.Notices)
	f.s.mu.Unlock()
	if notices != 0 {
		t.Errorf("%d notices kept for a device that was not saved", notices)
	}
	if _, open := f.s.Pairing(); !open {
		t.Fatal("the link closed though nothing was paired")
	}
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	p = f.dialPair()
	p.send(t, request(secretOf(l), "phone"))
	if got := p.reply(); got != "pending" {
		t.Fatalf("answered %q", got)
	}
	if _, open := f.s.Pairing(); open {
		t.Error("the link stayed open after it paired")
	}
}

// A raise to Owner that cannot be saved is not made, and its notice goes.
// With the list of notices full, that notice had pushed out the oldest,
// which was lost.
func TestARaiseThatCannotBeSavedKeepsTheNotices(t *testing.T) {
	f := setup(t)
	_, id := f.device("d", proto.RoleWatch)
	f.s.mu.Lock()
	for i := len(f.s.data.Notices); i < maxNotices; i++ {
		f.s.data.Notices = append(f.s.data.Notices, Notice{ID: fmt.Sprint("n", i), Kind: NoticeRole})
	}
	before := slices.Clone(f.s.data.Notices)
	f.s.mu.Unlock()
	path := filepath.Join(f.dir, listFile)
	os.Remove(path)
	// A folder in the list's place cannot be replaced by a file.
	if err := os.MkdirAll(filepath.Join(path, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := f.s.SetRole(id, proto.RoleOwner, Shell, ""); err == nil {
		t.Fatal("raised though nothing was saved")
	}
	f.s.mu.Lock()
	after := slices.Clone(f.s.data.Notices)
	f.s.mu.Unlock()
	if !slices.Equal(before, after) {
		t.Errorf("notices changed: %d before, %d after", len(before), len(after))
	}
}

// A key already listed is not paired again, under another name or link, and an
// oversized passkey is refused. Neither uses up the link.
func TestAPairingOfAListedKeyOrOversizedPasskeyIsRefused(t *testing.T) {
	f := setup(t)
	first, d := f.paired("phone")
	if _, err := f.s.Verify(context.Background(), d.Fingerprint, true, Shell); err != nil {
		t.Fatal(err)
	}
	l := f.link()
	again := f.dialPairAs(first.dev)
	again.send(t, request(secretOf(l), "phone again"))
	if got := again.reply(); got != "" {
		t.Errorf("the same key paired again: %q", got)
	}
	b, _ := json.Marshal(map[string]any{"pair": map[string]any{"secret": secretOf(l), "name": "tablet",
		"passkey": map[string]any{"id": strings.Repeat("x", maxPasskey+1), "publicKey": "AA"}}})
	big := f.dialPair()
	big.send(t, string(b))
	if got := big.reply(); got != "" {
		t.Errorf("an oversized passkey: %q", got)
	}
	if list, _ := f.s.List(); len(list) != 1 {
		t.Errorf("listed %d devices, want the first alone", len(list))
	}
	// The link is still open for a pairing that is fine.
	ok := f.dialPair()
	ok.send(t, request(secretOf(l), "tablet"))
	if got := ok.reply(); got != "pending" {
		t.Errorf("after the refusals the link answered %q", got)
	}
}

// A write the disk had no room for leaves part of a line. The next audit
// entry is a line of its own all the same, and is listed.
func TestAnAuditEntryAfterAWriteCutShortIsKept(t *testing.T) {
	a := OpenAudit(t.TempDir(), nil, nil)
	a.Write(Entry{Action: "pair"})
	f, err := os.OpenFile(a.Path(), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`{"action":"rev`); err != nil {
		t.Fatal(err)
	}
	f.Close()
	a.Write(Entry{Action: "delete branch"})
	all, err := a.List(Filter{})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range all {
		got = append(got, e.Action)
	}
	if !slices.Equal(got, []string{"delete branch", "pair"}) {
		t.Errorf("listed %v", got)
	}
}

// Audit entries the disk has no room for are logged as one full disk, not one
// line each to a log on that same disk, and the next to fit is kept.
func TestAuditEntriesOnAFullDiskAreSaidOnce(t *testing.T) {
	var logs bytes.Buffer
	logger := log.New(&logs, "", 0)
	a := OpenAudit(t.TempDir(), logger, diskroom.New("/state", logger))
	room := false
	a.appendLine = func(path string, line []byte) error {
		if !room {
			return &fs.PathError{Op: "write", Path: path, Err: api.ErrDiskFull}
		}
		return store.AppendLine(path, line)
	}
	for range 20 {
		a.Write(Entry{Action: "pair", DeviceID: id.New(4)})
	}
	room = true
	a.Write(Entry{Action: "delete branch"})
	if n := strings.Count(logs.String(), "\n"); n != 2 || !strings.Contains(logs.String(), "the audit log") {
		t.Errorf("logged %d lines, want the full disk and room again:\n%s", n, logs.String())
	}
	if all, err := a.List(Filter{}); err != nil || len(all) != 1 || all[0].Action != "delete branch" {
		t.Errorf("listed %+v, %v", all, err)
	}
}

// A device waiting to be verified does not wait past its link's expiry when
// the clock is put back: one added at a time still to come has lapsed.
func TestAClockPutBackDoesNotKeepADeviceWaiting(t *testing.T) {
	f := setup(t)
	clock := newClock()
	o := Options{Dir: t.TempDir(), Machine: "build-01", Relay: f.relay, Now: clock.Now}
	f.open(o)
	f.paired("watch")
	f.s.Close()
	clock.Advance(-time.Hour)
	f.open(o)
	if list, _ := f.s.List(); len(list) != 0 {
		t.Fatal("with the clock put back an hour, still waiting", list)
	}
}

// A target is redacted as it is written, so the downloaded log holds no
// secret even when a caller names one.
func TestTheAuditLogHoldsNoSecret(t *testing.T) {
	a := OpenAudit(t.TempDir(), nil, nil)
	for _, s := range redacttest.Secrets {
		a.Write(Entry{Action: ActionRole, Target: s.Line, Outcome: OutcomeOK})
	}
	a.Close()
	got, err := os.ReadFile(a.Path())
	if err != nil {
		t.Fatal(err)
	}
	redacttest.Leaked(t, string(got))
}
