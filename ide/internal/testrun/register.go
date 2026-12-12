package testrun

import (
	"context"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

// Register serves the tests methods.
func Register(srv *api.Server, r *Runner) {
	project := func(id string) error {
		_, err := r.d.Resolve(proto.CheckoutParams{ProjectID: id})
		return err
	}
	srv.Handle("tests.start", api.Func(func(ctx context.Context, _ *api.Conn, p proto.TestStartParams) (proto.TestStarted, error) {
		return r.Start(ctx, p)
	}))
	srv.Handle("tests.startOne", api.Func(func(ctx context.Context, _ *api.Conn, p proto.TestStartOneParams) (proto.TestStarted, error) {
		return r.StartOne(ctx, p)
	}))
	srv.Handle("tests.stop", api.Func(func(_ context.Context, _ *api.Conn, p proto.TestRunParams) (proto.Empty, error) {
		return proto.Empty{}, r.Stop(p)
	}))
	srv.Handle("tests.status", api.Func(func(_ context.Context, _ *api.Conn, p proto.ProjectParams) (proto.TestTree, error) {
		if err := project(p.ProjectID); err != nil {
			return proto.TestTree{}, err
		}
		return r.Status(p.ProjectID), nil
	}))
	srv.Handle("tests.history", api.Func(func(_ context.Context, _ *api.Conn, p proto.ProjectParams) (proto.TestHistory, error) {
		if err := project(p.ProjectID); err != nil {
			return proto.TestHistory{}, err
		}
		return r.History(p.ProjectID), nil
	}))
	srv.Handle("tests.output", api.Func(func(_ context.Context, _ *api.Conn, p proto.TestOutputParams) (proto.TestOutput, error) {
		return r.Output(p)
	}))
	srv.Handle("tests.coverage", api.Func(func(_ context.Context, _ *api.Conn, p proto.TestRunParams) (proto.Coverage, error) {
		return r.Coverage(p)
	}))
}
