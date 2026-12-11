package autostart

import (
	"context"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

// Register answers host.autostart and host.setAutostart. local reports
// whether a call came from this computer: only such a call may turn starting
// at sign-in on, since it runs a program whenever the user signs in. Any owner
// may turn it off.
func Register(srv *api.Server, a *Autostart, local func(context.Context) bool, record func(ctx context.Context, action, target string)) {
	for method, h := range handlers(a, local, record) {
		srv.Handle(method, h)
	}
}

func handlers(a *Autostart, local func(context.Context) bool, record func(ctx context.Context, action, target string)) map[string]api.Handler {
	reply := func(ctx context.Context) (proto.Autostart, error) {
		on, err := a.On()
		if err != nil {
			return proto.Autostart{}, api.Errorf(proto.CodeUnavailable, "%v", err)
		}
		return proto.Autostart{On: on, Local: local(ctx)}, nil
	}
	return map[string]api.Handler{
		"host.autostart": api.Func(func(ctx context.Context, _ *api.Conn, _ proto.Empty) (proto.Autostart, error) {
			return reply(ctx)
		}),
		"host.setAutostart": api.Func(func(ctx context.Context, _ *api.Conn, p proto.AutostartParams) (proto.Autostart, error) {
			if p.On && !local(ctx) {
				return proto.Autostart{}, api.ErrAtThisComputer
			}
			if err := a.Set(p.On); err != nil {
				return proto.Autostart{}, api.Errorf(proto.CodeUnavailable, "%v", err)
			}
			action := "autostart_off"
			if p.On {
				action = "autostart_on"
			}
			record(ctx, action, "")
			return reply(ctx)
		}),
	}
}
