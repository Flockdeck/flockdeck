package main

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/secure"
	"github.com/jmwri/flockdeck/ide/internal/trust"
	"github.com/jmwri/flockdeck/ide/internal/tunnel"
)

// theTunnel is the tunnel as the trust store and the remote commands see it.
type theTunnel struct{ *tunnel.Remote }

func (t theTunnel) Status() trust.RemoteStatus {
	s := t.Remote.Status()
	out := trust.RemoteStatus{Enabled: s.Enabled, Connected: s.Connected, Relay: s.Relay, ClientOrigin: s.ClientOrigin, Error: s.Error, Refused: s.Refused, Imported: s.Imported}
	if s.Verify != nil {
		out.Verify = &trust.Verify{URL: s.Verify.URL, MatchCode: s.Verify.MatchCode, Expires: s.Verify.Expires}
	}
	return out
}

func (t theTunnel) Enable(ctx context.Context, o trust.EnableOptions) (string, error) {
	return t.Remote.Enable(ctx, tunnel.EnableOptions(o))
}

func (t theTunnel) SetRoutes(ctx context.Context, routes []trust.Route) error {
	return t.Remote.SetRoutes(ctx, tunnelRoutes(routes))
}

func (t theTunnel) OpenRendezvous(ctx context.Context, hash string, ttl time.Duration) error {
	return t.Remote.OpenRendezvous(ctx, hash, ttl)
}

func tunnelRoutes(in []trust.Route) []tunnel.Route {
	out := make([]tunnel.Route, len(in))
	for i, r := range in {
		out[i] = tunnel.Route(r)
	}
	return out
}

// newRemote makes the tunnel's side of the running host. ctx is the host's
// lifetime; the returned function ends every tunnel.
func newRemote(ctx context.Context, dir string, store *trust.Store, srv *api.Server, logger *log.Logger) (trust.Remote, func()) {
	machine, err := os.Hostname()
	if err != nil {
		machine = "this computer"
	}
	r := tunnel.NewRemote(tunnel.Config{
		StateDir: dir, API: srv,
		// The previous app's directory sits beside this one.
		LegacyDir: filepath.Join(filepath.Dir(dir), "flockdeck"), Devices: store,
		Pairing:   store.Pairing,
		Pair:      func(ctx context.Context, c *secure.Conn) { store.ServePairing(ctx, c) },
		Routes:    func() []tunnel.Route { return tunnelRoutes(store.Routes()) },
		Context:   store.Context,
		OnRefused: store.Refused,
		Log:       logger,
	}, machine)
	t := theTunnel{r}
	store.SetRelay(t)
	// A tunnel that cannot start leaves the local IDE as it is.
	if err := r.Start(ctx); err != nil {
		logger.Print(err)
	}
	return t, r.Close
}
