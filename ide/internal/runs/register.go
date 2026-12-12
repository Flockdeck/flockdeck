package runs

import (
	"context"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

// Terminals runs commands in a project's shells.
type Terminals interface {
	// Run starts the user's shell in dir as a terminal of the project, with
	// env added to the host's environment, titled title, and types command
	// into it with Enter.
	Run(project, dir, title, command string, env []string, cols, rows int) (proto.Terminal, error)
	// Close ends a terminal of the project. One that is gone, or is not one
	// of the project's shells, is left as it is.
	Close(project, id string)
}

// Deps are what the run methods use around the Book: a checkout's folder, a
// folder of it, the terminals, and the audit log.
type Deps struct {
	Resolve   func(proto.CheckoutParams) (string, error)
	Folder    func(dir, p string) (string, error)
	Terminals Terminals
	Record    func(ctx context.Context, action, target string)
	Broadcast func(event string, data any)
}

// Register serves the runs methods.
func Register(srv *api.Server, b *Book, d Deps) {
	project := func(id string) error {
		_, err := d.Resolve(proto.CheckoutParams{ProjectID: id})
		return err
	}
	changed := func(id string) { d.Broadcast("runs.changed", proto.ProjectParams{ProjectID: id}) }
	srv.Handle("runs.list", api.Func(func(_ context.Context, c *api.Conn, p proto.ProjectParams) (proto.RunList, error) {
		if err := project(p.ProjectID); err != nil {
			return proto.RunList{}, err
		}
		list := b.List(p.ProjectID)
		if c.Role() != proto.RoleOwner {
			for i := range list {
				list[i].Command = ""
				list[i].Env = nil
			}
			return proto.RunList{Runs: list}, nil
		}
		return proto.RunList{Runs: list, Unreadable: b.Unreadable()}, nil
	}))
	srv.Handle("runs.told", api.Func(func(context.Context, *api.Conn, proto.Empty) (proto.Empty, error) {
		b.Told()
		return proto.Empty{}, nil
	}))
	srv.Handle("runs.save", api.Func(func(ctx context.Context, _ *api.Conn, p proto.RunSaveParams) (proto.RunConfig, error) {
		if err := project(p.ProjectID); err != nil {
			return proto.RunConfig{}, err
		}
		r, err := b.Save(p.ProjectID, p.Run)
		if err != nil {
			return r, err
		}
		d.Record(ctx, "run save", r.Name+": "+r.Command)
		changed(p.ProjectID)
		return r, nil
	}))
	srv.Handle("runs.delete", api.Func(func(ctx context.Context, _ *api.Conn, p proto.RunParams) (proto.Empty, error) {
		if err := project(p.ProjectID); err != nil {
			return proto.Empty{}, err
		}
		r, err := b.Get(p.ProjectID, p.ID)
		if err != nil {
			return proto.Empty{}, nil // already gone
		}
		if err := b.Delete(p.ProjectID, p.ID); err != nil {
			return proto.Empty{}, err
		}
		d.Record(ctx, "run delete", r.Name)
		changed(p.ProjectID)
		return proto.Empty{}, nil
	}))
	srv.Handle("runs.start", api.Func(func(ctx context.Context, _ *api.Conn, p proto.RunStartParams) (proto.Terminal, error) {
		r, err := b.Get(p.ProjectID, p.ID)
		if err != nil {
			return proto.Terminal{}, err
		}
		if r.Command != p.Command {
			return proto.Terminal{}, api.Errorf(proto.CodeConflict, "%s has changed since it was shown; check the command and run it again", r.Name)
		}
		dir, err := d.Resolve(p.CheckoutParams)
		if err != nil {
			return proto.Terminal{}, err
		}
		at, err := d.Folder(dir, r.Folder)
		if err != nil {
			return proto.Terminal{}, err
		}
		env, err := Environ(dir, r)
		if err != nil {
			return proto.Terminal{}, err
		}
		if p.Replace != "" {
			d.Terminals.Close(p.ProjectID, p.Replace)
		}
		t, err := d.Terminals.Run(p.ProjectID, at, r.Name, r.Command, env, p.Cols, p.Rows)
		if err != nil {
			return t, err
		}
		d.Record(ctx, "run start", r.Name+": "+r.Command)
		return t, nil
	}))
}
