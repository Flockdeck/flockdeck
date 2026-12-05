package main

import (
	"context"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"slices"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/account"
	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/push"
	"github.com/jmwri/flockdeck/ide/internal/secure"
	"github.com/jmwri/flockdeck/ide/internal/term"
	"github.com/jmwri/flockdeck/ide/internal/trust"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/proctree"
)

// newRemote makes the tunnel's side of the running host. It is nil until the
// tunnel is wired in, and the commands that need it then say so.
// ctx is the host's lifetime; the returned function ends every tunnel.
var newRemote func(ctx context.Context, dir string, store *trust.Store, srv *api.Server, logger *log.Logger) (trust.Remote, func())

// serveRemote adds the device list to the running host: the devices methods and
// the endpoint of the remote commands. The caller runs the returned function
// before it closes the store.
func serveRemote(ctx context.Context, dir string, store *trust.Store, srv *api.Server, mux *http.ServeMux, terms *term.Manager, pushes *push.Service, logger *log.Logger) (stop func()) {
	stop = func() {}
	store.OnChange(func() { srv.Broadcast("device.changed", proto.Device{SafetyCode: []string{}}) })
	identity := func() (*secure.Identity, error) { return secure.LoadHostIdentity(dir) }
	trust.Register(srv, store, func() secure.PublicKeys {
		id, err := identity()
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				logger.Print(err)
			}
			return secure.PublicKeys{}
		}
		return id.Public()
	})
	control := &trust.Control{
		Store: store, Identity: identity,
		InTerminal: func(pid int) bool { return descends(pid, terms.PIDs(), proctree.Parents()) },
	}
	if newRemote != nil {
		control.Remote, stop = newRemote(ctx, dir, store, srv, logger)
		if r, ok := control.Remote.(push.Relay); ok {
			pushes.SetRelay(r)
		}
		if t, ok := control.Remote.(account.Tunnel); ok {
			account.Register(srv, account.Options{Tunnel: t, Local: trust.IsLocal, Record: store.Record, Disconnect: store.Disconnect, Log: logger})
			go watchRelay(ctx, t.Status, srv.Broadcast, relayCheck)
		}
	}
	trust.RegisterGrants(srv, store, trust.GrantOptions{
		Host: func() secure.PublicKeys {
			id, err := identity()
			if err != nil {
				return secure.PublicKeys{}
			}
			return id.Public()
		},
		Origin: func() string {
			if control.Remote == nil {
				return ""
			}
			if st := control.Remote.Status(); st.Enabled {
				return st.ClientOrigin
			}
			return ""
		},
	})
	mux.Handle(trust.ControlPath, control.Handler(srv.Token()))
	for _, n := range store.Notices() {
		if !n.Seen {
			logger.Printf("notice: %s (flockdeck remote notices --seen to acknowledge)", noticeText(n, nil))
		}
	}
	return stop
}

const relayCheck = 5 * time.Second

// watchRelay tells open windows while the relay cannot be reached or has
// refused this machine (s-offline). It never sends the error's text. It says so again on each check, so a window opened later hears it too, and
// sends an empty message once when it is over.
func watchRelay(ctx context.Context, status func() trust.RemoteStatus, send func(string, any), every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	offline := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		s := status()
		was := offline
		offline = s.Enabled && !s.Connected && s.Error != ""
		switch {
		case offline:
			why := proto.RelayUnreachable
			if s.Refused {
				why = proto.RelayRefused
			}
			send("host.notice", proto.HostNotice{Kind: proto.NoticeOffline, Message: why})
		case was:
			send("host.notice", proto.HostNotice{Kind: proto.NoticeOffline})
		}
	}
}

// descends reports whether pid is one of roots or a descendant of one.
func descends(pid int, roots []int, parents map[int]int) bool {
	for hops := 0; pid > 1 && hops < 64; hops++ {
		if slices.Contains(roots, pid) {
			return true
		}
		pid = parents[pid]
	}
	return false
}
