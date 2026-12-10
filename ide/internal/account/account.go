// Package account answers the remote.* methods: the remote switch, the relay
// and what the relay says of the account.
package account

import (
	"context"
	"errors"
	"log"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/trust"
	"github.com/jmwri/flockdeck/ide/proto"
)

// Info is what the relay says of this computer's account.
type Info struct {
	Email, Plan, SignIn, EmailPairing string
	Subscribed                        bool
	Desktops, Devices                 int
}

// ErrNotRegistered is the answer when this computer has no credential at a relay.
var ErrNotRegistered = errors.New("this computer is not registered with a relay")

// ErrBillingUnsupported is the answer of a relay with no billing, and of one
// too old to have the route.
var ErrBillingUnsupported = errors.New("this relay cannot open billing from here")

// Tunnel is remote access as the running host has it.
type Tunnel interface {
	trust.Remote
	Details(ctx context.Context) (Info, error)
	SetEmailPairing(ctx context.Context, mode string) error
	BillingLink(ctx context.Context) (string, time.Time, error)
	Retry()
	Desktops
}

// Options are what the methods need of the host.
type Options struct {
	Tunnel Tunnel
	// DefaultRelay is the relay shown while none has been chosen.
	DefaultRelay string
	// Local reports whether a call came from this computer.
	Local  func(ctx context.Context) bool
	Record func(ctx context.Context, action, target string)
	// Disconnect drops remote connections and removes the relay's routes,
	// while the relay can still be told.
	Disconnect func(ctx context.Context)
	Log        *log.Logger
	// OpenURL opens a page in this computer's browser.
	OpenURL func(url string) error
}

// ErrOpeningOff is OpenURL's answer where the host was told to open nothing.
var ErrOpeningOff = errors.New("FLOCKDECK_NO_OPEN is set, so Flockdeck opens nothing on this computer")

// replyFirst is how long a device that turns remote access off is given to get
// its answer before the tunnel it came through closes.
var replyFirst = 500 * time.Millisecond

func state(ctx context.Context, o Options) proto.RemoteState {
	st := o.Tunnel.Status()
	out := proto.RemoteState{
		Enabled: st.Enabled, Connected: st.Connected, Relay: st.Relay, ClientOrigin: st.ClientOrigin,
		Error: st.Error, Imported: st.Imported, Local: o.Local(ctx),
	}
	if st.Verify != nil {
		out.Verify = &proto.RemoteVerify{URL: st.Verify.URL, MatchCode: st.Verify.MatchCode, Expires: st.Verify.Expires.Format(time.RFC3339)}
	}
	if out.Relay == "" {
		out.Relay = o.DefaultRelay
	}
	a, err := o.Tunnel.Details(ctx)
	switch {
	case errors.Is(err, ErrNotRegistered):
	case err != nil:
		out.AccountError = err.Error()
	default:
		out.Account = &proto.RelayAccount{
			Email: a.Email, Plan: a.Plan, Subscribed: a.Subscribed, Desktops: a.Desktops, Devices: a.Devices,
			SignIn: a.SignIn, EmailPairing: a.EmailPairing,
		}
	}
	return out
}

type methods struct {
	get          func(context.Context, *api.Conn, proto.Empty) (proto.RemoteState, error)
	set          func(context.Context, *api.Conn, proto.RemoteSetParams) (proto.RemoteState, error)
	emailPairing func(context.Context, *api.Conn, proto.EmailPairingParams) (proto.RemoteState, error)
	billingLink  func(context.Context, *api.Conn, proto.BillingLinkParams) (proto.BillingLink, error)
}

// Register answers the remote.* methods, and returns the account's desktops
// for the commands.
func Register(srv *api.Server, o Options) *Service {
	m := handlers(o)
	srv.Handle("remote.get", api.Func(m.get))
	srv.Handle("remote.retry", api.Func(func(context.Context, *api.Conn, proto.Empty) (proto.Empty, error) {
		o.Tunnel.Retry()
		return proto.Empty{}, nil
	}))
	srv.Handle("remote.set", api.Func(m.set))
	srv.Handle("remote.emailPairing", api.Func(m.emailPairing))
	srv.Handle("remote.billingLink", api.Func(m.billingLink))
	s := New(o)
	registerDesktops(srv, s)
	return s
}

func registerDesktops(srv *api.Server, s *Service) {
	srv.Handle("remote.desktops", api.Func(func(ctx context.Context, _ *api.Conn, _ proto.Empty) (proto.DesktopList, error) {
		list, err := s.Desktops(ctx)
		out := proto.DesktopList{Desktops: make([]proto.Desktop, 0, len(list))}
		for _, d := range list {
			w := proto.Desktop{ID: d.ID, Name: d.Name, Online: d.Online, Self: d.Self}
			if !d.LastSeen.IsZero() {
				w.LastSeen = d.LastSeen.UTC().Format(time.RFC3339)
			}
			out.Desktops = append(out.Desktops, w)
		}
		return out, err
	}))
	srv.Handle("remote.removeDesktop", api.Func(func(ctx context.Context, _ *api.Conn, p proto.RemoveDesktopParams) (proto.RemovedDesktop, error) {
		left, err := s.RemoveDesktop(ctx, p.ID, s.o.Local(ctx))
		return proto.RemovedDesktop{Left: left}, err
	}))
	srv.Handle("remote.joinCode", api.Func(func(ctx context.Context, _ *api.Conn, _ proto.Empty) (proto.JoinCode, error) {
		code, expires, err := s.JoinCode(ctx)
		return proto.JoinCode{Code: code, ExpiresAt: expires.UTC().Format(time.RFC3339)}, err
	}))
}

func handlers(o Options) methods {
	return methods{
		get: func(ctx context.Context, _ *api.Conn, _ proto.Empty) (proto.RemoteState, error) {
			return state(ctx, o), nil
		},
		set: func(ctx context.Context, _ *api.Conn, p proto.RemoteSetParams) (proto.RemoteState, error) {
			st := o.Tunnel.Status()
			local := o.Local(ctx)
			if !p.Enabled {
				o.Record(ctx, "remote off", "")
				disable := func(ctx context.Context) error {
					if o.Disconnect != nil {
						o.Disconnect(ctx)
					}
					return o.Tunnel.Disable(ctx)
				}
				if local {
					if err := disable(ctx); err != nil {
						return proto.RemoteState{}, err
					}
					return state(ctx, o), nil
				}
				time.AfterFunc(replyFirst, func() {
					if err := disable(context.Background()); err != nil {
						o.Log.Printf("remote: turning remote access off: %v", err)
					}
				})
				out := state(ctx, o)
				out.Enabled, out.Connected = false, false
				return out, nil
			}
			// Turning it on, or pointing it elsewhere, is for the machine itself.
			if !local {
				return proto.RemoteState{}, api.ErrAtThisComputer
			}
			if _, err := o.Tunnel.Enable(ctx, trust.EnableOptions{Relay: p.Relay, Join: strings.TrimSpace(p.Join), Invite: strings.TrimSpace(p.Invite)}); err != nil {
				return proto.RemoteState{}, api.Errorf(proto.CodeUnavailable, "%v", err)
			}
			target := p.Relay
			if target == "" {
				target = st.Relay
			}
			o.Record(ctx, "remote on", target)
			return state(ctx, o), nil
		},
		emailPairing: func(ctx context.Context, _ *api.Conn, p proto.EmailPairingParams) (proto.RemoteState, error) {
			switch p.Mode {
			case "off":
			case "link+code", "link":
				if !o.Local(ctx) {
					return proto.RemoteState{}, api.ErrAtThisComputer
				}
			default:
				return proto.RemoteState{}, api.Errorf(proto.CodeInvalid, "email pairing is off, link+code or link")
			}
			if err := o.Tunnel.SetEmailPairing(ctx, p.Mode); err != nil {
				return proto.RemoteState{}, api.Errorf(proto.CodeUnavailable, "%v", err)
			}
			o.Record(ctx, "email pairing", p.Mode)
			return state(ctx, o), nil
		},
		billingLink: func(ctx context.Context, _ *api.Conn, p proto.BillingLinkParams) (proto.BillingLink, error) {
			link, expires, err := o.Tunnel.BillingLink(ctx)
			if errors.Is(err, ErrBillingUnsupported) {
				// The client tells this apart by its code.
				return proto.BillingLink{}, api.Errorf(proto.CodeNotFound, "%v", err)
			}
			if err != nil {
				return proto.BillingLink{}, api.Errorf(proto.CodeUnavailable, "%v", err)
			}
			// No target: the link is a credential.
			o.Record(ctx, "billing link", "")
			out := proto.BillingLink{ExpiresAt: expires.UTC().Format(time.RFC3339)}
			// A device's own browser opens its link; the host's screen is
			// not where that person is.
			if !p.Open || !o.Local(ctx) {
				out.URL = link
				return out, nil
			}
			// Opened from here, the link never reaches the page. The opener's
			// own error may quote it, so that is neither passed on nor logged.
			err = errors.New("no opener")
			if o.OpenURL != nil {
				err = o.OpenURL(link)
			}
			if errors.Is(err, ErrOpeningOff) {
				return proto.BillingLink{}, api.Errorf(proto.CodeUnavailable, "%v", ErrOpeningOff)
			}
			if err != nil {
				return proto.BillingLink{}, api.Errorf(proto.CodeUnavailable, "Flockdeck could not open your browser. Try again, or press Billing on a paired phone or browser")
			}
			out.Opened = true
			return out, nil
		},
	}
}
