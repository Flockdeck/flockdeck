package desk

import (
	"context"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

// fakeHost is a host's API with sessions, over a real local socket.
type fakeHost struct {
	srv  *api.Server
	page string

	mu       sync.Mutex
	sessions []proto.Session
}

func newFakeHost(t *testing.T, sessions ...proto.Session) *fakeHost {
	t.Helper()
	h := &fakeHost{srv: api.New(api.Options{}), sessions: sessions}
	h.srv.Handle("sessions.list", api.Func(func(context.Context, *api.Conn, proto.Empty) (proto.SessionList, error) {
		h.mu.Lock()
		defer h.mu.Unlock()
		return proto.SessionList{Sessions: append([]proto.Session{}, h.sessions...)}, nil
	}))
	ts := httptest.NewServer(h.srv)
	t.Cleanup(ts.Close)
	h.page = PageURL(strings.TrimPrefix(ts.URL, "http://"), h.srv.Token())
	return h
}

func (h *fakeHost) set(sessions ...proto.Session) {
	h.mu.Lock()
	h.sessions = sessions
	h.mu.Unlock()
}

// The app's client hears the sessions as the page does: the list, then each
// change, and the list again when one exits, which may have closed it.
func TestClientFollowsTheSessions(t *testing.T) {
	a := proto.Session{ID: "a", Name: "fix the tests", State: proto.StateWorking}
	host := newFakeHost(t, a)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := Dial(ctx, host.page, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	got := make(chan []proto.Session, 8)
	go func() { _ = c.Sessions(ctx, func(s []proto.Session) { got <- s }) }()
	next := func() []proto.Session {
		t.Helper()
		select {
		case s := <-got:
			return s
		case <-ctx.Done():
			t.Fatal("no sessions came")
			return nil
		}
	}
	if s := next(); len(s) != 1 || s[0].State != proto.StateWorking {
		t.Fatalf("first: %+v", s)
	}
	a.State = proto.StateWaiting
	host.srv.Broadcast("session.changed", a)
	b := proto.Session{ID: "b", Name: "docs", State: proto.StateWorking}
	host.srv.Broadcast("session.changed", b)
	if s := next(); len(s) != 1 || s[0].State != proto.StateWaiting {
		t.Fatalf("after a change: %+v", s)
	}
	if s := next(); len(s) != 2 || s[1].ID != "b" {
		t.Fatalf("after a new one: %+v", s)
	}
	host.set(b)
	host.srv.Broadcast("session.exited", proto.SessionExited{ID: "a", Ended: true})
	if s := next(); len(s) != 1 || s[0].ID != "b" {
		t.Fatalf("after one closed: %+v", s)
	}
}

// A page address without its token is refused before anything is dialled,
// and a wrong token is refused by the host.
func TestClientNeedsTheToken(t *testing.T) {
	host := newFakeHost(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	noToken, _, _ := strings.Cut(host.page, "#")
	if _, err := Dial(ctx, noToken, "test"); err == nil {
		t.Error("dialled without a token")
	}
	wrong := strings.Replace(host.page, host.srv.Token(), "not-the-token", 1)
	if _, err := Dial(ctx, wrong, "test"); err == nil {
		t.Error("dialled with another token")
	}
}

// The token goes to nothing but this computer: an address elsewhere is
// refused before anything is dialled.
func TestClientDialsOnlyThisComputer(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, page := range []string{
		PageURL("192.0.2.1:8080", "secret"),
		PageURL("example.com:80", "secret"),
		PageURL("localhost.example.com:80", "secret"),
	} {
		if _, err := Dial(ctx, page, "test"); err == nil || !strings.Contains(err.Error(), "not on this computer") {
			t.Errorf("%s: %v", page, err)
		}
	}
}
