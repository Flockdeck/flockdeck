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
	"github.com/jmwri/flockdeck/ide/internal/tunnel"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/guard"
	"github.com/jmwri/flockdeck/internal/proctree"
)

// serveRemote adds the device list to the running host: the devices methods and
// the endpoint of the remote commands. The caller runs the returned function
// before it closes the store.
func serveRemote(ctx context.Context, dir string, store *trust.Store, srv *api.Server, mux *http.ServeMux, terms *term.Manager, pushes *push.Service, logger *log.Logger) (stop func()) {
	store.OnChange(func() { srv.Broadcast("device.changed", proto.Device{SafetyCode: []string{}}) })
	store.OnEmailPaired(pushes.EmailPaired)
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
		InTerminal: inTerminal(terms.PIDs),
	}
	control.Remote, stop = newRemote(ctx, dir, store, srv, logger)
	if r, ok := control.Remote.(push.Relay); ok {
		pushes.SetRelay(r)
	}
	if t, ok := control.Remote.(account.Tunnel); ok {
		control.Desktops = commandDesktops{account.Register(srv, account.Options{Tunnel: t, DefaultRelay: tunnel.DefaultRelay, Local: trust.IsLocal, Record: store.Record, Disconnect: store.Disconnect, Log: logger, OpenURL: openPage(openBrowser)})}
		go guard.Loop(ctx, "watching the relay", func(ctx context.Context) { watchRelay(ctx, t.Status, srv.Broadcast, srv.Connected, relayCheck) })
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

// watchRelay tells open windows when the relay is unreachable or refuses this
// machine, without the error text. It repeats on each check and sends an empty
// message once it is over. With no window open there is no one to tell, and
// it waits for one.
func watchRelay(ctx context.Context, status func() trust.RemoteStatus, send func(string, any), connected func() <-chan struct{}, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	offline := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-connected():
		}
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

// inTerminal reports whether a process descends from one of the terminals
// pids lists, as the process table says now.
func inTerminal(pids func() []int) func(pid int) bool {
	return func(pid int) bool { return descends(pid, pids(), proctree.Parents()) }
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

// commandDesktops is the account's desktops as the remote commands use them.
// The commands run at this computer.
type commandDesktops struct{ *account.Service }

func (c commandDesktops) Desktops(ctx context.Context) ([]trust.Desktop, error) {
	list, err := c.Service.Desktops(ctx)
	out := make([]trust.Desktop, len(list))
	for i, d := range list {
		out[i] = trust.Desktop(d)
	}
	return out, err
}

func (c commandDesktops) Find(ctx context.Context, ref string) (trust.Desktop, error) {
	d, err := c.Service.Find(ctx, ref)
	return trust.Desktop(d), err
}

func (c commandDesktops) Remove(ctx context.Context, id string) (bool, error) {
	return c.Service.RemoveDesktop(ctx, id, true)
}

func (c commandDesktops) Deletable(ctx context.Context) (trust.Deletable, error) {
	a, err := c.Service.Deletable(ctx)
	return trust.Deletable{Email: a.Email, Plan: a.Plan, Desktops: a.Desktops}, err
}

func (c commandDesktops) DeleteAccount(ctx context.Context, confirm string) (int, error) {
	return c.Service.DeleteAccount(ctx, confirm, true)
}

func (c commandDesktops) JoinCode(ctx context.Context) (string, time.Time, error) {
	return c.Service.JoinCode(ctx, true)
}
