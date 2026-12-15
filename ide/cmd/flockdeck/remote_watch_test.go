package main

import (
	"context"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/trust"
	"github.com/jmwri/flockdeck/ide/proto"
)

func TestWatchRelaySaysWhenItGoesAndComesBack(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	states := []trust.RemoteStatus{
		{Enabled: true, Connected: true},
		{Enabled: true, Error: "dial tcp 10.0.0.1:443: no route"},
		{Enabled: true, Error: "refused", Refused: true},
		{Enabled: true, Connected: true},
	}
	i := 0
	status := func() trust.RemoteStatus {
		s := states[min(i, len(states)-1)]
		i++
		return s
	}
	sent := make(chan proto.HostNotice, 8)
	open := make(chan struct{})
	close(open)
	go watchRelay(ctx, status, func(_ string, data any) { sent <- data.(proto.HostNotice) }, func() <-chan struct{} { return open }, time.Millisecond)
	for _, want := range []string{proto.RelayUnreachable, proto.RelayRefused, ""} {
		select {
		case n := <-sent:
			if n.Kind != proto.NoticeOffline || n.Message != want {
				t.Fatalf("got %+v, want message %q", n, want)
			}
		case <-time.After(30 * time.Second):
			t.Fatal("nothing was said")
		}
	}
}

// With no window open there is no one to tell of the relay, and the watch
// does not look: a host left running with no window looked 12 times a minute.
func TestWatchRelayWaitsForAWindow(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	looked := make(chan struct{}, 1024)
	status := func() trust.RemoteStatus {
		looked <- struct{}{}
		return trust.RemoteStatus{Enabled: true, Connected: true}
	}
	window := make(chan struct{})
	go watchRelay(ctx, status, func(string, any) {}, func() <-chan struct{} { return window }, time.Millisecond)
	select {
	case <-looked:
		t.Fatal("with no window open the watch looked at the relay")
	case <-time.After(100 * time.Millisecond):
	}
	close(window)
	select {
	case <-looked:
	case <-time.After(30 * time.Second):
		t.Fatal("with a window open the watch never looked")
	}
}
