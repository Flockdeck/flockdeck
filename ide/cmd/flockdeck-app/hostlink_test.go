package main

import (
	"context"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/cmd/flockdeck-app/attention"
	"github.com/jmwri/flockdeck/ide/cmd/flockdeck-app/relaunch"
	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/desk"
	"github.com/jmwri/flockdeck/ide/proto"
)

// shown is the tray, badge, notifier, window and actions of a Desk, as far
// as the link's test reads them.
type shown struct {
	mu      sync.Mutex
	menu    []string
	notices []attention.Notice
}

func (s *shown) Show(m attention.Menu) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.menu = s.menu[:0]
	for _, it := range m.Items {
		s.menu = append(s.menu, it.Label)
	}
}
func (s *shown) Notify(n attention.Notice) {
	s.mu.Lock()
	s.notices = append(s.notices, n)
	s.mu.Unlock()
}
func (*shown) SetCount(int)           {}
func (*shown) Withdraw()              {}
func (*shown) Focused() bool          { return false }
func (*shown) IsOpen() bool           { return false }
func (*shown) SetRestartPending(bool) {}
func (*shown) Open()                  {}
func (*shown) OpenSession(string)     {}
func (*shown) Pair()                  {}
func (*shown) OpenUpdates()           {}
func (*shown) SetStartAtSignIn(bool)  {}
func (*shown) RestartToUpdate()       {}
func (*shown) RestartHost()           {}
func (*shown) Quit()                  {}

// until waits for ok, failing the test as what after a while.
func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal(what)
		}
	}
}

// The link reads what the host has found to install when it connects, which
// the tray offers, and follows what it finds after, which is told.
func TestTheLinkFollowsTheReleasesTheHostFinds(t *testing.T) {
	srv := api.New(api.Options{Version: "v1.0.41"})
	srv.Handle("sessions.list", api.Func(func(context.Context, *api.Conn, proto.Empty) (proto.SessionList, error) {
		return proto.SessionList{Sessions: []proto.Session{}}, nil
	}))
	srv.Handle("host.updateStatus", api.Func(func(context.Context, *api.Conn, proto.Empty) (proto.UpdateStatus, error) {
		return proto.UpdateStatus{Latest: "v1.0.42", Available: true, Phase: "idle"}, nil
	}))
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	s := &shown{}
	d := attention.New(s, s, s, s, s)
	h := &hostLink{desk: d, updater: relaunch.New("dev", "", s, s, nil), changed: make(chan struct{}, 1)}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { h.follow(ctx, desk.PageURL(strings.TrimPrefix(ts.URL, "http://"), srv.Token())); close(done) }()
	t.Cleanup(func() { cancel(); <-done })

	offered := func(label string) func() bool {
		return func() bool { s.mu.Lock(); defer s.mu.Unlock(); return slices.Contains(s.menu, label) }
	}
	until(t, "the release found was not offered", offered("Install Flockdeck 1.0.42…"))
	srv.Broadcast("host.update", proto.UpdateStatus{Latest: "v1.0.43", Available: true, Phase: "idle"})
	until(t, "the release found later was not offered", offered("Install Flockdeck 1.0.43…"))
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.notices) != 1 || s.notices[0].Body != "Flockdeck 1.0.43 is ready to install" {
		t.Errorf("notices %+v", s.notices)
	}
}
