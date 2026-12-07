package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/trust"
)

func TestEnableWaitsForTheFirstDial(t *testing.T) {
	asked := 0
	var out bytes.Buffer
	c := &remoteCmd{out: &out, do: func(_ context.Context, op string, _ trust.Request) (trust.Reply, error) {
		asked++
		return trust.Reply{Status: &trust.RemoteStatus{Enabled: true, Connected: asked > 1, Relay: "r"}}, nil
	}}
	st := c.settled(context.Background(), &trust.RemoteStatus{Enabled: true, Relay: "r"}, time.Millisecond)
	if !st.Connected || asked != 2 {
		t.Fatal(st, asked)
	}
	// With no host running there is nothing to wait for.
	asked = 0
	c.do = func(context.Context, string, trust.Request) (trust.Reply, error) {
		asked++
		return trust.Reply{Status: &trust.RemoteStatus{}}, nil
	}
	if c.settled(context.Background(), &trust.RemoteStatus{Enabled: true}, time.Millisecond); asked != 1 {
		t.Fatal(asked)
	}
}

func TestStatusSaysWhatToDoAfterARefusal(t *testing.T) {
	var out bytes.Buffer
	(&remoteCmd{out: &out}).status(&trust.RemoteStatus{Enabled: true, Relay: "r", Refused: true, Error: "x"})
	if !strings.Contains(out.String(), "flockdeck remote disable, then flockdeck remote enable") {
		t.Fatal(out.String())
	}
}
