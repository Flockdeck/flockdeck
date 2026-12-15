package term

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

// noProject marks the shells opened with no project. Project ids never hold it.
const noProject = "~"

// remoteWindow is the most of a terminal's output in flight to a remote
// viewer. The stream's whole window is 2 s of a 1 Mbit link, all of it time
// the viewer is behind; two frames keep such a link full.
const remoteWindow = 128 << 10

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
		// What the reader holds is counted as it grows, so that a connection
		// can attach many terminals and only the ones behind use memory.
		// Attached here, so that the replay length given is what is sent.
		// A remote viewer starts with less, and skips ahead rather than fall
		// behind a busy terminal.
		r, replay, err := t.AttachBudget(Budget(c.Reserve), c.Remote())
		if err != nil {
			return res, err
		}
		res.Replay = replay
		// Closed when the stream is over, whether or not it started.
		res.Stream, err = c.Stream(ctx, func(s *api.Stream) error {
			if c.Remote() {
				s.Narrow(remoteWindow)
			}
			for {
				out, err := r.NextPaced(s.Context())
				switch {
				case errors.Is(err, io.EOF), s.Context().Err() != nil:
					return nil
				case errors.Is(err, ErrLagged):
					return api.Errorf(proto.CodeUnavailable, "this connection fell behind the terminal's output")
				case err != nil:
					return err
				}
				if _, err := s.Write(out); err != nil {
					return nil // the client reset the stream or went
				}
			}
		}, r.Close)
		if err != nil {
			r.Close()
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
		// Every window learns the size, so one that did not set it can fit it.
		_, err = t.Resize(p.Cols, p.Rows, p.By, func(info proto.Terminal) {
			srv.Broadcast("term.resized", proto.TermResized{ID: info.ID, Cols: info.Cols, Rows: info.Rows, By: info.SizedBy})
		})
		return proto.Empty{}, err
	}))
	srv.Handle("term.rename", api.Func(func(_ context.Context, _ *api.Conn, p proto.TermRenameParams) (proto.Terminal, error) {
		title, err := shellTitle(p.Title)
		if err != nil {
			return proto.Terminal{}, err
		}
		t, err := m.Get(p.ID)
		if err != nil {
			return proto.Terminal{}, err
		}
		if t.project == noProject {
			return proto.Terminal{}, api.Errorf(proto.CodeInvalid, "the sign-in terminal keeps its name")
		}
		info := t.Rename(title)
		// Every window shows the new name in its tab.
		srv.Broadcast("term.renamed", info)
		return info, nil
	}))
	srv.Handle("term.close", api.Func(func(_ context.Context, _ *api.Conn, p proto.IDParams) (proto.Empty, error) {
		t, err := m.Get(p.ID)
		if err != nil {
			return proto.Empty{}, err
		}
		if t.owned {
			// Closed here it would read as Claude Code ending unexpectedly.
			return proto.Empty{}, api.Errorf(proto.CodeInvalid, "end the session to close its terminal")
		}
		return proto.Empty{}, t.Close()
	}))
}

// maxTitle is the longest name a terminal can be given, in characters.
const maxTitle = 60

// shellTitle is a name asked for a terminal, trimmed, or why it cannot be one.
func shellTitle(asked string) (string, error) {
	title := strings.TrimSpace(asked)
	switch {
	case title == "":
		return "", api.Errorf(proto.CodeInvalid, "type a name")
	case utf8.RuneCountInString(title) > maxTitle:
		return "", api.Errorf(proto.CodeInvalid, "a name has at most %d characters", maxTitle)
	// Nothing a screen hides, such as a bidi override, so that one shell's
	// name cannot pass for another's.
	case api.Hidden(title, ""):
		return "", api.Errorf(proto.CodeInvalid, "a name is one line of text")
	}
	return title, nil
}
