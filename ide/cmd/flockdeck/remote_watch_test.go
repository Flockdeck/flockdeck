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
	go watchRelay(ctx, status, func(_ string, data any) { sent <- data.(proto.HostNotice) }, time.Millisecond)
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
