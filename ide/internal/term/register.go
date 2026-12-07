package term

import (
	"context"
	"errors"
	"io"
	"os"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

// noProject marks the shells opened with no project. Project ids never hold it.
const noProject = "~"

// Register serves the term methods from m. resolve gives the folder of a
// project's checkout, and refuses one that is not the project's.
func Register(srv *api.Server, m *Manager, resolve func(proto.CheckoutParams) (string, error)) {
	srv.Handle("term.open", api.Func(func(_ context.Context, _ *api.Conn, p proto.TermOpenParams) (proto.Terminal, error) {
		// With no project named, a shell in the user's home folder: signing
		// in to Claude has to work before any project is open.
		var dir string
		var err error
		project := p.ProjectID
		if project == "" && p.Checkout == "" {
			project = noProject
			dir, err = os.UserHomeDir()
		} else {
			dir, err = resolve(p.CheckoutParams)
		}
		if err != nil {
			return proto.Terminal{}, err
		}
		t, err := m.Start(Spec{Dir: dir, Cols: p.Cols, Rows: p.Rows, Project: project})
		if err != nil {
			return proto.Terminal{}, err
		}
		return t.Info(), nil
	}))
	srv.Handle("term.list", api.Func(func(_ context.Context, c *api.Conn, p proto.ProjectParams) (proto.TermList, error) {
		project := p.ProjectID
		if project == "" {
			project = noProject
		}
		// A shell with no project is the sign-in terminal, whose output holds
		// the login URL. A watching device is told of none, and not refused:
		// every device lists these when no project is open.
		if project == noProject && c.Role() != proto.RoleOwner {
			return proto.TermList{Terminals: []proto.Terminal{}}, nil
		}
		return proto.TermList{Terminals: m.Shells(project)}, nil
	}))
	srv.Handle("term.attach", api.Func(func(ctx context.Context, c *api.Conn, p proto.IDParams) (proto.TermAttachResult, error) {
		var res proto.TermAttachResult
		t, err := m.Get(p.ID)
		if err != nil {
			return res, err
		}
		if t.project == noProject && c.Role() != proto.RoleOwner {
			return res, api.Errorf(proto.CodeForbidden, "a watching device cannot read a shell opened with no project")
		}
		res.Terminal = t.Info()
		res.Replay = t.ReplayLen()
		// The most a reader can come to hold.
		release, err := c.Reserve(proto.TermReplaySize + maxBacklog)
		if err != nil {
			return res, err
		}
		res.Stream, err = c.Stream(ctx, func(s *api.Stream) error {
			// Attached here, so that a stream which never starts leaves no
			// reader behind.
			r := t.Attach()
			defer r.Close()
			for {
				out, err := r.Next(s.Context())
				switch {
				case errors.Is(err, io.EOF), s.Context().Err() != nil:
					return nil
				case errors.Is(err, ErrLagged):
					return api.Errorf(proto.CodeUnavailable, "the terminal's output ran ahead of this connection")
				case err != nil:
					return err
				}
				if _, err := s.Write(out); err != nil {
					return nil // the client reset the stream or went
				}
			}
		}, release)
		if err != nil {
			release()
		}
		return res, err
	}))
	// Ordered, so that keystrokes arrive as typed.
	srv.HandleOrdered("term.input", api.Func(func(_ context.Context, _ *api.Conn, p proto.TermInputParams) (proto.Empty, error) {
		t, err := m.Get(p.ID)
		if err != nil {
			return proto.Empty{}, err
		}
		return proto.Empty{}, t.Input([]byte(p.Data))
	}))
	srv.HandleOrdered("term.resize", api.Func(func(_ context.Context, _ *api.Conn, p proto.TermResizeParams) (proto.Empty, error) {
		t, err := m.Get(p.ID)
		if err != nil {
			return proto.Empty{}, err
		}
		return proto.Empty{}, t.Resize(p.Cols, p.Rows)
	}))
	srv.Handle("term.close", api.Func(func(_ context.Context, _ *api.Conn, p proto.IDParams) (proto.Empty, error) {
		t, err := m.Get(p.ID)
		if err != nil {
			return proto.Empty{}, err
		}
		return proto.Empty{}, t.Close()
	}))
}
