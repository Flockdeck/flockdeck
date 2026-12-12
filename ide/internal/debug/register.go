package debug

import (
	"context"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

// Register serves the debug methods. Each needs an Owner, which the method
// table already requires before a handler runs.
func Register(srv *api.Server, g *Debugger) {
	srv.Handle("debug.start", api.Func(func(ctx context.Context, _ *api.Conn, p proto.DebugStartParams) (proto.DebugStarted, error) {
		return g.Start(ctx, p)
	}))
	srv.Handle("debug.startTest", api.Func(func(ctx context.Context, _ *api.Conn, p proto.DebugStartTestParams) (proto.DebugStarted, error) {
		return g.StartTest(ctx, p)
	}))
	srv.Handle("debug.adapters", api.Func(func(context.Context, *api.Conn, proto.Empty) (proto.DebugAdapters, error) {
		return g.Adapters(), nil
	}))
	srv.Handle("debug.stop", api.Func(func(ctx context.Context, _ *api.Conn, p proto.DebugSessionParams) (proto.Empty, error) {
		s, err := g.session(p.Session)
		if err != nil {
			return proto.Empty{}, nil // already ended
		}
		g.d.Record(ctx, "debug stop", s.current().Run)
		s.stop()
		return proto.Empty{}, nil
	}))
	for method, command := range map[string]string{"debug.continue": "continue", "debug.next": "next", "debug.stepIn": "stepIn", "debug.stepOut": "stepOut"} {
		srv.Handle(method, api.Func(func(ctx context.Context, _ *api.Conn, p proto.DebugThreadParams) (proto.Empty, error) {
			s, err := g.session(p.Session)
			if err != nil {
				return proto.Empty{}, err
			}
			return proto.Empty{}, s.step(ctx, command, p.Thread)
		}))
	}
	srv.Handle("debug.pause", api.Func(func(ctx context.Context, _ *api.Conn, p proto.DebugThreadParams) (proto.Empty, error) {
		s, err := g.session(p.Session)
		if err != nil {
			return proto.Empty{}, err
		}
		return proto.Empty{}, s.pause(ctx, p.Thread)
	}))
	srv.Handle("debug.runTo", api.Func(func(ctx context.Context, _ *api.Conn, p proto.DebugRunToParams) (proto.Empty, error) {
		s, err := g.session(p.Session)
		if err != nil {
			return proto.Empty{}, err
		}
		return proto.Empty{}, s.runTo(ctx, p)
	}))
	srv.Handle("debug.threads", api.Func(func(ctx context.Context, _ *api.Conn, p proto.DebugSessionParams) (proto.DebugThreads, error) {
		s, err := g.session(p.Session)
		if err != nil {
			return proto.DebugThreads{}, err
		}
		return s.threads(ctx)
	}))
	srv.Handle("debug.evaluate", api.Func(func(ctx context.Context, _ *api.Conn, p proto.DebugEvaluateParams) (proto.DebugVariable, error) {
		s, err := g.session(p.Session)
		if err != nil {
			return proto.DebugVariable{}, err
		}
		return s.evaluate(ctx, p)
	}))
	srv.Handle("debug.stack", api.Func(func(ctx context.Context, _ *api.Conn, p proto.DebugThreadParams) (proto.DebugStack, error) {
		s, err := g.session(p.Session)
		if err != nil {
			return proto.DebugStack{}, err
		}
		return s.stack(ctx, p.Thread)
	}))
	srv.Handle("debug.scopes", api.Func(func(ctx context.Context, _ *api.Conn, p proto.DebugFrameParams) (proto.DebugScopes, error) {
		s, err := g.session(p.Session)
		if err != nil {
			return proto.DebugScopes{}, err
		}
		return s.scopes(ctx, p.Frame)
	}))
	srv.Handle("debug.setVariable", api.Func(func(ctx context.Context, _ *api.Conn, p proto.DebugSetVariableParams) (proto.DebugVariable, error) {
		s, err := g.session(p.Session)
		if err != nil {
			return proto.DebugVariable{}, err
		}
		v, err := s.setVariable(ctx, p)
		if err == nil {
			g.d.Record(ctx, "debug set variable", p.Name)
		}
		return v, err
	}))
	srv.Handle("debug.variables", api.Func(func(ctx context.Context, _ *api.Conn, p proto.DebugVariablesParams) (proto.DebugVariables, error) {
		s, err := g.session(p.Session)
		if err != nil {
			return proto.DebugVariables{}, err
		}
		return s.variables(ctx, p)
	}))
	srv.Handle("debug.status", api.Func(func(_ context.Context, _ *api.Conn, p proto.ProjectParams) (proto.DebugState, error) {
		if _, err := g.d.Resolve(proto.CheckoutParams{ProjectID: p.ProjectID}); err != nil {
			return proto.DebugState{}, err
		}
		return g.Status(p.ProjectID), nil
	}))
	srv.Handle("debug.breakpoints", api.Func(func(_ context.Context, _ *api.Conn, p proto.ProjectParams) (proto.DebugBreakpoints, error) {
		if _, err := g.d.Resolve(proto.CheckoutParams{ProjectID: p.ProjectID}); err != nil {
			return proto.DebugBreakpoints{}, err
		}
		return g.Breakpoints(p.ProjectID), nil
	}))
	srv.Handle("debug.setBreakpoints", api.Func(func(ctx context.Context, _ *api.Conn, p proto.DebugSetBreakpointsParams) (proto.DebugBreakpoints, error) {
		bps, err := g.SetBreakpoints(ctx, p)
		if err == nil {
			g.d.Record(ctx, "debug breakpoints", p.Path)
		}
		return bps, err
	}))
}
