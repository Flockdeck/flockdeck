package main

import (
	"bytes"
	"context"
	"errors"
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

func TestEnableOnARelayThatVerifiesEmail(t *testing.T) {
	v := &trust.Verify{URL: "https://relay.example/auth/verify#abc", MatchCode: "ABCD-1234", Expires: time.Now().Add(time.Hour)}
	asked := 0
	var out bytes.Buffer
	c := &remoteCmd{out: &out, do: func(_ context.Context, op string, _ trust.Request) (trust.Reply, error) {
		asked++
		if asked < 3 {
			return trust.Reply{Status: &trust.RemoteStatus{Verify: v}}, nil
		}
		return trust.Reply{Status: &trust.RemoteStatus{Enabled: true, Relay: "r"}}, nil
	}}
	st, err := c.verifyEmail(context.Background(), &trust.RemoteStatus{Verify: v}, time.Millisecond)
	if err != nil || !st.Enabled {
		t.Fatal(st, err)
	}
	for _, want := range []string{"https://relay.example/auth/verify#abc", "ABCD-1234", "Email verified."} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("%q missing from %s", want, out.String())
		}
	}
	// The relay ending the wait without an account says why.
	c.do = func(context.Context, string, trust.Request) (trust.Reply, error) {
		return trust.Reply{Status: &trust.RemoteStatus{Error: "the email was not verified in time"}}, nil
	}
	if _, err := c.verifyEmail(context.Background(), &trust.RemoteStatus{Verify: v}, time.Millisecond); err == nil || !strings.Contains(err.Error(), "not verified in time") {
		t.Fatal(err)
	}
	// Ctrl+C cancels the registration.
	var ops []string
	c.do = func(_ context.Context, op string, _ trust.Request) (trust.Reply, error) {
		ops = append(ops, op)
		return trust.Reply{Status: &trust.RemoteStatus{Verify: v}}, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.verifyEmail(ctx, &trust.RemoteStatus{Verify: v}, time.Hour); err == nil || len(ops) != 1 || ops[0] != "disable" {
		t.Fatal(err, ops)
	}
}

// A status the host could not give is an error, not "off".
func TestStatusThatFailedPrintsNoState(t *testing.T) {
	var out strings.Builder
	c := &remoteCmd{out: &out, do: func(context.Context, string, trust.Request) (trust.Reply, error) {
		return trust.Reply{}, errors.New("the running host did not answer")
	}}
	if err := c.run(context.Background(), "status", nil, trust.Request{}, false); err == nil || out.Len() != 0 {
		t.Fatalf("%v, printed %q", err, out.String())
	}
}
