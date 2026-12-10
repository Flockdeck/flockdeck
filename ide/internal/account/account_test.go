package account

import (
	"context"
	"errors"
	"io"
	"log"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/trust"
	"github.com/jmwri/flockdeck/ide/internal/tunnel"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/testiso"
)

func TestMain(m *testing.M) { os.Exit(testiso.Main(m)) }

type fake struct {
	Tunnel
	enabled  string
	join     string
	disabled chan struct{}
	billing  error
}

func (f *fake) Status() trust.RemoteStatus {
	return trust.RemoteStatus{Enabled: true, Relay: "https://one"}
}
func (f *fake) Enable(_ context.Context, o trust.EnableOptions) (string, error) {
	f.enabled, f.join = o.Relay, o.Join+"/"+o.Invite
	return "", nil
}
func (f *fake) Disable(context.Context) error {
	close(f.disabled)
	return nil
}
func (f *fake) Retry() {}

func (f *fake) BillingLink(context.Context) (string, time.Time, error) {
	return "https://billing.example/start?t=secret", time.Date(2026, 12, 10, 6, 10, 0, 0, time.UTC), f.billing
}

func (f *fake) Details(context.Context) (tunnel.AccountInfo, error) {
	return tunnel.AccountInfo{}, tunnel.ErrNotRegistered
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
	if _, err := h.emailPairing(ctx, nil, proto.EmailPairingParams{Mode: "link"}); err == nil {
		t.Fatal("a device turned pairing by email on")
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

// The link is a credential, so the audit says one was made and not what it was.
// A relay with no billing is told apart by its code, which the page acts on.
func TestBillingLink(t *testing.T) {
	var recorded []string
	f := &fake{}
	h := handlers(Options{
		Tunnel: f,
		Record: func(_ context.Context, action, target string) { recorded = append(recorded, action+":"+target) },
	})
	got, err := h.billingLink(context.Background(), nil, proto.Empty{})
	if err != nil || got != (proto.BillingLink{URL: "https://billing.example/start?t=secret", ExpiresAt: "2026-12-10T06:10:00Z"}) {
		t.Fatal(got, err)
	}
	f.billing = tunnel.ErrBillingUnsupported
	var coded *proto.Error
	if _, err := h.billingLink(context.Background(), nil, proto.Empty{}); !errors.As(err, &coded) || coded.Code != proto.CodeNotFound {
		t.Fatal(err)
	}
	if strings.Join(recorded, ",") != "billing link:" {
		t.Errorf("recorded %v", recorded)
	}
}
