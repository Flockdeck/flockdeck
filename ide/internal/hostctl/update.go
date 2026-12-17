package hostctl

import (
	"context"
	"errors"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/daily"
	"github.com/jmwri/flockdeck/ide/internal/update"
	"github.com/jmwri/flockdeck/ide/proto"
)

// Updates are what the update, restart and quit methods need of the host.
type Updates struct {
	Updater  *update.Updater
	Sessions func() (open, working int)
	// Local reports whether a call came from this computer.
	Local  func(ctx context.Context) bool
	Record func(ctx context.Context, action, target string)
	// Quit ends the host.
	Quit func()
}

func (u Updates) status(local bool, current string) proto.UpdateStatus {
	s := u.Updater.State()
	open, working := u.Sessions()
	out := proto.UpdateStatus{
		Current: current, Versions: s.Versions, Latest: s.Latest, Available: s.Available,
		Phase: s.Phase, Staged: s.Staged, Error: s.Error, Open: open, Working: working, Local: local,
	}
	if out.Versions == nil {
		out.Versions = []string{}
	}
	if !s.CheckedAt.IsZero() {
		out.CheckedAt = s.CheckedAt.UTC().Format(time.RFC3339)
	}
	return out
}

func coded(err error) error {
	if errors.Is(err, update.ErrBusy) {
		return api.Errorf(proto.CodeConflict, "%v", err)
	}
	return api.Errorf(proto.CodeUnavailable, "%v", err)
}

// Notify sends every client the status after it changes. Local is false in it:
// a client keeps what its own calls told it.
func (u Updates) Notify(srv *api.Server, current string) {
	srv.Broadcast("host.update", u.status(false, current))
}

// RegisterUpdates answers host.updateStatus, checkUpdate, install, restart and
// quit.
func RegisterUpdates(srv *api.Server, current string, u Updates) {
	for method, h := range u.handlers(current) {
		srv.Handle(method, h)
	}
}

func (u Updates) handlers(current string) map[string]api.Handler {
	m := map[string]api.Handler{}
	reply := func(ctx context.Context) proto.UpdateStatus { return u.status(u.Local(ctx), current) }
	m["host.updateStatus"] = api.Func(func(ctx context.Context, _ *api.Conn, _ proto.Empty) (proto.UpdateStatus, error) {
		return reply(ctx), nil
	})
	m["host.checkUpdate"] = api.Func(func(ctx context.Context, _ *api.Conn, _ proto.Empty) (proto.UpdateStatus, error) {
		if err := u.Updater.Check(ctx); errors.Is(err, update.ErrBusy) {
			return proto.UpdateStatus{}, coded(err)
		}
		return reply(ctx), nil // a failed check is in the status
	})
	m["host.install"] = api.Func(func(ctx context.Context, _ *api.Conn, p proto.InstallParams) (proto.UpdateStatus, error) {
		u.Record(ctx, "update", p.Version)
		// A device that goes away must not leave half a download behind.
		ctx2, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Hour)
		defer cancel()
		if err := u.Updater.Install(ctx2, p.Version, p.WhenIdle); err != nil {
			return proto.UpdateStatus{}, coded(err)
		}
		return reply(ctx), nil
	})
	m["host.restart"] = api.Func(func(ctx context.Context, _ *api.Conn, p proto.RestartParams) (proto.UpdateStatus, error) {
		if p.Cancel {
			u.Updater.Cancel()
			return reply(ctx), nil
		}
		u.Record(ctx, "restart", "")
		if err := u.Updater.Restart(p.WhenIdle); err != nil {
			return proto.UpdateStatus{}, coded(err)
		}
		return reply(ctx), nil
	})
	m["host.quit"] = api.Func(func(ctx context.Context, _ *api.Conn, _ proto.Empty) (proto.Empty, error) {
		if !u.Local(ctx) {
			return proto.Empty{}, api.ErrAtMachine
		}
		u.Record(ctx, "quit", "")
		time.AfterFunc(300*time.Millisecond, u.Quit)
		return proto.Empty{}, nil
	})
	return m
}

// Daily checks for a release once a day while enabled says so, and tells ready
// of each new one. It never installs. A build that is not of a release, or one
// with updates off in the environment, asks nothing of the network.
func Daily(ctx context.Context, u *update.Updater, enabled func() bool, ready func(version string)) {
	if !u.Released() || update.Off() {
		return
	}
	checkDaily(ctx, u, enabled, ready, time.Now, time.Minute, time.Hour)
}

// latest is what checkDaily needs of the updater.
type latest interface {
	CheckLatest(ctx context.Context) error
	State() update.State
}

// checkDaily checks once a day, by daily.Run, while enabled says so. A check that
// fails, as it does while the network is down, is tried again at the next
// look.
func checkDaily(ctx context.Context, u latest, enabled func() bool, ready func(version string), now func() time.Time, first, every time.Duration) {
	told := ""
	daily.Run(ctx, now, first, every, func(ctx context.Context) bool {
		if !enabled() || u.CheckLatest(ctx) != nil {
			return false
		}
		if s := u.State(); s.Available && s.Latest != told {
			told = s.Latest
			ready(s.Latest)
		}
		return true
	})
}
