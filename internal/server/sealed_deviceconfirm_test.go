package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/internal/e2e"
	"github.com/jmwri/flockdeck/internal/remote"
	"github.com/jmwri/flockdeck/internal/store"
)

// Confirmations put to paired devices (sealed_deviceconfirm.go).

type confirmEnv struct {
	*sealedEnv
	repo string

	mu     sync.Mutex
	err    error
	hidden map[string]bool
	swap   map[string]string // device id to the roster key it is listed with
	pushes []map[string]remote.Notification
}

// newConfirmEnv has no window at the desk and two full, verified devices: "full",
// which holds Control agents, and "second", which does not until granted.
func newConfirmEnv(t *testing.T) *confirmEnv {
	t.Helper()
	srv, _, repo := newRepoServer(t)
	withOrigin(t, repo)
	e := &confirmEnv{sealedEnv: newSealedEnvFor(t, srv), repo: repo, hidden: map[string]bool{}, swap: map[string]string{}}
	priv, err := e2e.GenerateStaticKey()
	if err != nil {
		t.Fatal(err)
	}
	e.devs["second"] = &sealedTestDevice{id: "second", priv: priv}
	e.fake.capable["second"] = true
	e.fake.devicePub["second"] = priv.PublicKey()
	e.fake.keys["second"] = priv.PublicKey().Bytes()
	e.fake.setState("second", priv.PublicKey().Bytes(), remote.Verified)
	putAccess(t, srv, "second", store.DeviceAccess{Role: store.RoleFull})
	srv.rosterDevices = func(context.Context) ([]remote.Device, error) {
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.err != nil {
			return nil, e.err
		}
		var out []remote.Device
		for id, d := range e.devs {
			if e.hidden[id] {
				continue
			}
			key := e2e.EncodePublicKey(d.priv.PublicKey())
			if k, ok := e.swap[id]; ok {
				key = k
			}
			out = append(out, remote.Device{ID: id, PublicKey: key})
		}
		return out, nil
	}
	srv.confirmPush = func(_ context.Context, notify func(string) (remote.Notification, bool)) {
		got := map[string]remote.Notification{}
		for _, id := range []string{"full", "second"} {
			if n, ok := notify(id); ok {
				got[id] = n
			}
		}
		e.mu.Lock()
		e.pushes = append(e.pushes, got)
		e.mu.Unlock()
	}
	e.timing(300*time.Millisecond, 30*time.Second)
	e.grantControl(t, "full")
	return e
}

func (e *confirmEnv) timing(delay, life time.Duration) {
	e.srv.sealed.mu.Lock()
	e.srv.sealed.timing.selfDelay = delay
	e.srv.sealed.timing.selfLife = life
	e.srv.sealed.timing.otherLife = life
	e.srv.sealed.mu.Unlock()
}

func (e *confirmEnv) set(fn func()) {
	e.mu.Lock()
	defer e.mu.Unlock()
	fn()
}

func (e *confirmEnv) phone(t *testing.T, id string) *sealedPhone {
	t.Helper()
	p, _ := e.open(t, id)
	return p
}

func (e *confirmEnv) commit(t *testing.T, p *sealedPhone) {
	t.Helper()
	dirty(t, e.repo)
	p.send(command{Cmd: "commit", Path: e.repo, Text: "from the phone", Req: "c"})
}

func (p *sealedPhone) confirm(state string) deviceConfirmMsg {
	p.t.Helper()
	for i := 0; i < 30; i++ {
		got := p.readType("deviceConfirm")
		if got["state"] != state {
			continue
		}
		b, _ := json.Marshal(got)
		var m deviceConfirmMsg
		if err := json.Unmarshal(b, &m); err != nil {
			p.t.Fatal(err)
		}
		return m
	}
	p.t.Fatalf("no deviceConfirm in state %s", state)
	return deviceConfirmMsg{}
}

func (p *sealedPhone) answer(id, nonce string, yes bool) {
	p.send(command{Cmd: "deviceConfirmAnswer", ID: id, Nonce: nonce, On: yes})
}

// goneNotice waits for the refusal of an answer that matched nothing.
func (p *sealedPhone) goneNotice() {
	p.t.Helper()
	// Other notices, such as the one a commit makes, may come first.
	for i := 0; i < 10; i++ {
		if p.readType("notice")["text"] == deviceYesGone {
			return
		}
	}
	p.t.Fatal("the answer was not refused")
}

func (e *confirmEnv) commits(t *testing.T, want string) {
	t.Helper()
	if got := commitCount(t, e.repo); got != want {
		t.Fatalf("%s commits, want %s", got, want)
	}
}

func openConfirms(s *Server) int {
	s.deskConfirms.mu.Lock()
	defer s.deskConfirms.mu.Unlock()
	return len(s.deskConfirms.by)
}

func TestDeviceConfirmSelfWaitsThenRuns(t *testing.T) {
	e := newConfirmEnv(t)
	e.timing(2*time.Second, 30*time.Second)
	p := e.phone(t, "full")
	e.commit(t, p)
	if got := p.gitState(confirmWaiting); got["by"] != bySelf {
		t.Fatalf("waiting = %v", got)
	}
	ask := p.confirm("ask")
	if !ask.Self || ask.DeviceID != "full" || len(ask.Nonce) != 32 || ask.NotBeforeMS <= 0 || ask.NotBeforeMS > 2000 || ask.Summary == "" {
		t.Fatalf("ask = %+v", ask)
	}
	start := time.Now()
	p.answer(ask.ID, ask.Nonce, true)
	if early := p.confirm(deviceConfirmEarly); early.NotBeforeMS <= 0 {
		t.Fatalf("early = %+v", early)
	}
	e.commits(t, "1")
	time.Sleep(2*time.Second - time.Since(start) + 100*time.Millisecond)
	p.answer(ask.ID, ask.Nonce, true)
	p.gitState(confirmAllowed)
	sealedWaitFor(t, "the commit", func() bool { return commitCount(t, e.repo) == "2" })
	// Once only.
	p.answer(ask.ID, ask.Nonce, true)
	p.goneNotice()
	e.commits(t, "2")
	sealedWaitFor(t, "the push to the others", func() bool {
		e.mu.Lock()
		defer e.mu.Unlock()
		// One at the ask and one after, in either order, none to the asker.
		if len(e.pushes) != 2 {
			return false
		}
		titles := map[string]bool{}
		for _, got := range e.pushes {
			_, self := got["full"]
			other, ok := got["second"]
			if self || !ok || !strings.HasPrefix(other.URL, "/") {
				return false
			}
			titles[other.Title] = true
		}
		return titles[deviceSelfAskPush] && titles[deviceSelfPush]
	})
}

func TestDeviceConfirmSelfNoIsAtOnceAndBacksOff(t *testing.T) {
	e := newConfirmEnv(t)
	e.timing(time.Hour, 2*time.Hour)
	p := e.phone(t, "full")
	e.commit(t, p)
	ask := p.confirm("ask")
	p.answer(ask.ID, ask.Nonce, false)
	p.gitState(confirmDenied)
	e.commit(t, p)
	p.gitState(confirmWait)
	e.commits(t, "1")
}

func TestDeviceConfirmForeignAndReplayedNonces(t *testing.T) {
	e := newConfirmEnv(t)
	p := e.phone(t, "full")
	other := e.phone(t, "full") // the same device, another socket
	e.commit(t, p)
	ask := p.confirm("ask")
	time.Sleep(400 * time.Millisecond)
	for _, n := range []string{"", "00000000000000000000000000000000"} {
		p.answer(ask.ID, n, true)
		p.goneNotice()
	}
	// The right nonce on another socket of the same device.
	other.answer(ask.ID, ask.Nonce, true)
	other.goneNotice()
	// The desk's command cannot answer it, from the phone or from a desk window.
	p.send(command{Cmd: "deskConfirmAnswer", ID: ask.ID, Nonce: ask.Nonce, On: true})
	p.readType("sealedRefused")
	desk := deskWindow(t, e.srv)
	e.srv.handleCommand(desk, command{Cmd: "deskConfirmAnswer", ID: ask.ID, Nonce: ask.Nonce, On: true})
	e.srv.handleCommand(desk, command{Cmd: "deviceConfirmAnswer", ID: ask.ID, Nonce: ask.Nonce, On: true})
	relay := &controlClient{out: make(chan []byte, 8), remote: true, device: "full"}
	relay.accessOf = func() store.DeviceAccess { return store.DeviceAccess{Role: store.RoleFull} }
	e.srv.handleCommand(relay, command{Cmd: "deviceConfirmAnswer", ID: ask.ID, Nonce: ask.Nonce, On: true})
	// A desk window that opened meanwhile has not taken it over.
	noDeskConfirm(t, desk)
	e.commits(t, "1")
	p.answer(ask.ID, ask.Nonce, true)
	p.gitState(confirmAllowed)
	sealedWaitFor(t, "the commit", func() bool { return commitCount(t, e.repo) == "2" })
}

func TestDeviceConfirmSecondDevice(t *testing.T) {
	e := newConfirmEnv(t)
	e.timing(time.Hour, 2*time.Hour)
	e.grantControl(t, "second")
	p := e.phone(t, "full")
	e.commit(t, p)
	if got := p.gitState(confirmWaiting); got["by"] != byDevice {
		t.Fatalf("waiting = %v", got)
	}
	// It was not connected when the question was made, and is asked on connect.
	q := e.phone(t, "second")
	ask := q.confirm("ask")
	if ask.Self || ask.DeviceID != "full" || ask.NotBeforeMS != 0 {
		t.Fatalf("ask = %+v", ask)
	}
	// The requester cannot answer, even knowing the other's nonce.
	p.answer(ask.ID, ask.Nonce, true)
	p.goneNotice()
	e.commits(t, "1")
	// No delay for a second device.
	q.answer(ask.ID, ask.Nonce, true)
	p.gitState(confirmAllowed)
	if done := q.confirm("done"); done.Outcome != confirmAllowed {
		t.Fatalf("done = %+v", done)
	}
	sealedWaitFor(t, "the commit", func() bool { return commitCount(t, e.repo) == "2" })
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.pushes) != 1 || len(e.pushes[0]) != 1 {
		t.Fatalf("pushes = %v", e.pushes)
	}
	if _, ok := e.pushes[0]["second"]; !ok {
		t.Fatalf("the waiting push went to %v", e.pushes[0])
	}
}

// A second device that cannot answer still counts: no self-confirm, no fallback.
func TestDeviceConfirmUnreachableSecondStillCounts(t *testing.T) {
	cases := map[string]func(e *confirmEnv){
		"offline":                 func(*confirmEnv) {},
		"left out of the roster":  func(e *confirmEnv) { e.hidden["second"] = true },
		"listed with another key": func(e *confirmEnv) { e.swap["second"] = e2e.EncodePublicKey(e.devs["full"].priv.PublicKey()) },
		"listed with no key":      func(e *confirmEnv) { e.swap["second"] = "" },
	}
	for name, arrange := range cases {
		t.Run(name, func(t *testing.T) {
			e := newConfirmEnv(t)
			e.grantControl(t, "second")
			e.set(func() { arrange(e) })
			e.timing(time.Millisecond, 700*time.Millisecond)
			p := e.phone(t, "full")
			e.commit(t, p)
			if got := p.gitState(confirmWaiting); got["by"] != byDevice {
				t.Fatalf("waiting = %v", got)
			}
			for {
				var m map[string]any
				if err := json.Unmarshal(p.frame(), &m); err != nil {
					t.Fatal(err)
				}
				if m["type"] == "deviceConfirm" {
					t.Fatalf("the requester was asked: %v", m)
				}
				if m["type"] == "gitConfirm" && m["state"] == confirmExpired {
					break
				}
			}
			e.commits(t, "1")
		})
	}
}

// The relay writes the roster and can forge a window of its own. A list asked
// for through it removes nothing, whether it leaves devices out or rekeys them.
func TestDeviceConfirmForgedRefreshPrunesNothing(t *testing.T) {
	for _, rekeyed := range []bool{false, true} {
		name := "left out"
		if rekeyed {
			name = "rekeyed"
		}
		t.Run(name, func(t *testing.T) {
			e := newConfirmEnv(t)
			e.grantControl(t, "second")
			key := func(id string) string { return e2e.EncodePublicKey(e.devs[id].priv.PublicKey()) }
			list := []remote.Device{{ID: "full", PublicKey: key("full")}}
			if rekeyed {
				list = append(list, remote.Device{ID: "second", PublicKey: key("full")}, remote.Device{ID: "viewer", PublicKey: key("full")})
				e.set(func() { e.swap["second"] = key("full") })
			} else {
				e.set(func() { e.hidden["second"], e.hidden["viewer"] = true, true })
			}
			body, err := json.Marshal(map[string]any{"devices": list})
			if err != nil {
				t.Fatal(err)
			}
			relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write(body)
			}))
			t.Cleanup(relay.Close)
			e.fake.client = remote.NewClient(&remote.Config{Relay: relay.URL, Token: "fdh_test"}, "v")

			window, err := dialRemoteControlDevice(e.ts, e.ts.URL, "full")
			if err != nil {
				t.Fatal(err)
			}
			defer window.CloseNow()
			sendCmd(t, window, command{Cmd: "remoteDevices"})
			if m := readRemoteMsg(t, window, "remoteDevices"); len(m["devices"].([]any)) != len(list) {
				t.Fatalf("the forged list was not served: %v", m)
			}
			ask(e.srv, func() bool { return true }) // let anything queued run
			time.Sleep(200 * time.Millisecond)
			if !e.srv.deviceAccess("second").Control {
				t.Error("the second device lost Control agents")
			}
			if got := e.srv.deviceRole("viewer"); got != store.RoleViewer {
				t.Errorf("the viewer is now %q", got)
			}
			p := e.phone(t, "full")
			e.commit(t, p)
			if got := p.gitState(confirmWaiting); got["by"] != byDevice {
				t.Fatalf("waiting = %v", got)
			}
		})
	}
}

func TestDeviceConfirmUnverifiedSecondDoesNotCount(t *testing.T) {
	e := newConfirmEnv(t)
	e.grantControl(t, "second")
	e.fake.setState("second", e.devs["second"].priv.PublicKey().Bytes(), remote.NotVerified)
	p := e.phone(t, "full")
	e.commit(t, p)
	if got := p.gitState(confirmWaiting); got["by"] != bySelf {
		t.Fatalf("waiting = %v", got)
	}
}

func TestDeviceConfirmRosterErrorRefuses(t *testing.T) {
	for name, arrange := range map[string]func(e *confirmEnv){
		"error":             func(e *confirmEnv) { e.err = errors.New("down") },
		"requester missing": func(e *confirmEnv) { e.hidden["full"] = true },
		"requester another": func(e *confirmEnv) { e.swap["full"] = e2e.EncodePublicKey(e.devs["second"].priv.PublicKey()) },
	} {
		t.Run(name, func(t *testing.T) {
			e := newConfirmEnv(t)
			e.set(func() { arrange(e) })
			p := e.phone(t, "full")
			e.commit(t, p)
			if got := p.gitState(confirmNoDesk); got["reason"] != reasonRoster {
				t.Fatalf("refusal = %v", got)
			}
			e.commits(t, "1")
		})
	}
}

// What changes between the ask and the yes ends it with nothing run.
func TestDeviceConfirmRecheckedAtTheYes(t *testing.T) {
	cases := []struct {
		name, want string
		change     func(t *testing.T, e *confirmEnv)
	}{
		{"roster gone", confirmOff, func(_ *testing.T, e *confirmEnv) { e.set(func() { e.err = errors.New("down") }) }},
		{"requester rekeyed", confirmOff, func(_ *testing.T, e *confirmEnv) {
			e.set(func() { e.swap["full"] = e2e.EncodePublicKey(e.devs["second"].priv.PublicKey()) })
		}},
		{"a second device allowed", confirmOff, func(t *testing.T, e *confirmEnv) { e.grantControl(t, "second") }},
		{"the repository moved", confirmMoved, func(t *testing.T, e *confirmEnv) {
			sealedGitRun(t, e.repo, "checkout", "-q", "-b", "elsewhere")
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newConfirmEnv(t)
			p := e.phone(t, "full")
			e.commit(t, p)
			ask := p.confirm("ask")
			tc.change(t, e)
			time.Sleep(400 * time.Millisecond)
			p.answer(ask.ID, ask.Nonce, true)
			p.gitState(tc.want)
			e.commits(t, "1")
		})
	}
}

// The second device loses the right between the ask and its yes.
func TestDeviceConfirmAnswererLosesTheRight(t *testing.T) {
	for name, change := range map[string]func(t *testing.T, e *confirmEnv){
		"control off": func(t *testing.T, e *confirmEnv) { e.setControl(t, "second", store.RoleFull, false, "") },
		"unverified": func(_ *testing.T, e *confirmEnv) {
			e.fake.setState("second", e.devs["second"].priv.PublicKey().Bytes(), remote.NotVerified)
		},
		"left the roster": func(_ *testing.T, e *confirmEnv) { e.set(func() { e.hidden["second"] = true }) },
	} {
		t.Run(name, func(t *testing.T) {
			e := newConfirmEnv(t)
			e.grantControl(t, "second")
			p := e.phone(t, "full")
			q := e.phone(t, "second")
			e.commit(t, p)
			ask := q.confirm("ask")
			change(t, e)
			e.srv.approveFile = approveFileCache{}
			q.answer(ask.ID, ask.Nonce, true)
			time.Sleep(700 * time.Millisecond)
			e.commits(t, "1")
		})
	}
}

// The requester's Control switched off, or its verification taken back, stops it.
func TestDeviceConfirmRightTakenAway(t *testing.T) {
	for name, change := range map[string]func(t *testing.T, e *confirmEnv){
		"control off": func(t *testing.T, e *confirmEnv) { e.setControl(t, "full", store.RoleFull, false, "") },
		"unverified": func(_ *testing.T, e *confirmEnv) {
			e.fake.setState("full", e.devs["full"].priv.PublicKey().Bytes(), remote.NotVerified)
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newConfirmEnv(t)
			p := e.phone(t, "full")
			e.commit(t, p)
			ask := p.confirm("ask")
			change(t, e)
			e.srv.approveFile = approveFileCache{}
			time.Sleep(400 * time.Millisecond)
			p.answer(ask.ID, ask.Nonce, true)
			time.Sleep(700 * time.Millisecond)
			e.commits(t, "1")
		})
	}
}

// The question dies with the socket that asked, and a new socket is not asked it.
func TestDeviceConfirmDiesWithTheSocket(t *testing.T) {
	e := newConfirmEnv(t)
	p := e.phone(t, "full")
	e.commit(t, p)
	ask := p.confirm("ask")
	_ = p.conn.CloseNow()
	sealedWaitFor(t, "the question to end", func() bool { return openConfirms(e.srv) == 0 })
	again := e.phone(t, "full")
	time.Sleep(400 * time.Millisecond)
	again.answer(ask.ID, ask.Nonce, true)
	again.goneNotice()
	e.commits(t, "1")
}

// An answering device's nonce dies with its socket; the next one gets another.
func TestDeviceConfirmSecondReconnects(t *testing.T) {
	e := newConfirmEnv(t)
	e.grantControl(t, "second")
	p := e.phone(t, "full")
	q := e.phone(t, "second")
	e.commit(t, p)
	first := q.confirm("ask")
	_ = q.conn.CloseNow()
	r := e.phone(t, "second")
	ask := r.confirm("ask")
	if ask.ID != first.ID || ask.Nonce == first.Nonce {
		t.Fatalf("first %+v, again %+v", first, ask)
	}
	r.answer(ask.ID, first.Nonce, true)
	r.goneNotice()
	e.commits(t, "1")
	r.answer(ask.ID, ask.Nonce, false)
	p.gitState(confirmDenied)
	e.commits(t, "1")
}

// A desk window, when open, is asked as before and no device is.
func TestDeviceConfirmDeskStillComesFirst(t *testing.T) {
	e := newConfirmEnv(t)
	e.grantControl(t, "second")
	e.set(func() { e.err = errors.New("down") }) // the desk path asks no roster
	desk := deskWindow(t, e.srv)
	p := e.phone(t, "full")
	e.commit(t, p)
	if got := p.gitState(confirmWaiting); got["by"] != byDesk {
		t.Fatalf("waiting = %v", got)
	}
	ask := nextDeskConfirm(t, desk)
	p.answer(ask.ID, ask.Nonce, true)
	p.goneNotice()
	e.commits(t, "1")
}
