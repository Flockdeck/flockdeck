package files

import (
	"context"
	"io"
	"path"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

// Register adds the projects and files methods to srv. The returned watcher
// reports files.changed once its Run is called.
func Register(srv *api.Server, p *Projects) *Watcher {
	w := NewWatcher(func(e proto.FilesChanged) { srv.Broadcast("files.changed", e) })

	srv.Handle("projects.list", api.Func(func(context.Context, *api.Conn, proto.Empty) (proto.ProjectList, error) {
		return proto.ProjectList{Projects: p.List()}, nil
	}))
	srv.Handle("projects.open", api.Func(func(_ context.Context, _ *api.Conn, q proto.ProjectOpenParams) (proto.Project, error) {
		return p.Open(q.Path)
	}))
	srv.Handle("projects.rename", api.Func(func(_ context.Context, _ *api.Conn, q proto.RenameParams) (proto.Project, error) {
		return p.Rename(q.ID, q.Name)
	}))
	srv.Handle("projects.close", api.Func(func(_ context.Context, _ *api.Conn, q proto.IDParams) (proto.Empty, error) {
		err := p.Close(q.ID)
		if err == nil {
			w.Forget(q.ID)
		}
		return proto.Empty{}, err
	}))

	srv.Handle("files.tree", api.Func(func(_ context.Context, _ *api.Conn, q proto.PathParams) (proto.TreeResult, error) {
		dir, err := p.Checkout(q.CheckoutParams)
		if err != nil {
			return proto.TreeResult{}, err
		}
		res, err := Tree(dir, q.Path)
		if err == nil {
			w.Seen(q.CheckoutParams, path.Clean(q.Path))
		}
		return res, err
	}))
	srv.Handle("files.names", api.Func(func(ctx context.Context, _ *api.Conn, q proto.CheckoutParams) (proto.NamesResult, error) {
		dir, err := p.Checkout(q)
		if err != nil {
			return proto.NamesResult{}, err
		}
		return Names(ctx, dir)
	}))

	read := api.Func(func(ctx context.Context, c *api.Conn, q proto.PathParams) (proto.ReadResult, error) {
		dir, err := p.Checkout(q.CheckoutParams)
		if err != nil {
			return proto.ReadResult{}, err
		}
		data, version, err := Read(dir, q.Path)
		if err != nil {
			return proto.ReadResult{}, err
		}
		w.Seen(q.CheckoutParams, path.Dir(path.Clean(q.Path)))
		id, err := c.Stream(ctx, func(s *api.Stream) error {
			// A client that resets the stream has stopped wanting it.
			_, _ = s.Write(data)
			return nil
		})
		return proto.ReadResult{Stream: id, Version: version, Size: int64(len(data))}, err
	})
	srv.Handle("files.read", read)
	srv.Handle("files.download", read)

	write := api.Func(func(ctx context.Context, c *api.Conn, q proto.WriteParams) (proto.StreamResult, error) {
		dir, err := p.Checkout(q.CheckoutParams)
		if err != nil {
			return proto.StreamResult{}, err
		}
		if _, err := cleanChange(q.Path); err != nil {
			return proto.StreamResult{}, err
		}
		if q.Size < 0 || q.Size > proto.MaxFileSize {
			return proto.StreamResult{}, api.Errorf(proto.CodeTooLarge, "the file is over %d MB", proto.MaxFileSize>>20)
		}
		id, err := c.Stream(ctx, func(s *api.Stream) error {
			data, err := Receive(s, q.Size)
			if err != nil {
				return err
			}
			return Write(dir, q.Path, q.ExpectedVersion, data)
		})
		return proto.StreamResult{Stream: id}, err
	})
	srv.Handle("files.write", write)
	srv.Handle("files.upload", write)

	srv.Handle("files.search", api.Func(func(ctx context.Context, c *api.Conn, q proto.SearchParams) (proto.StreamResult, error) {
		dir, err := p.Checkout(q.CheckoutParams)
		if err != nil {
			return proto.StreamResult{}, err
		}
		if err := checkQuery(q.Query); err != nil {
			return proto.StreamResult{}, err
		}
		id, err := c.Stream(ctx, func(s *api.Stream) error {
			err := Search(s.Context(), dir, q.Query, q.CaseSensitive, s)
			if isCancel(err) {
				return nil
			}
			return err
		})
		return proto.StreamResult{Stream: id}, err
	}))

	srv.Handle("files.watch", api.Func(func(_ context.Context, _ *api.Conn, q proto.CheckoutParams) (proto.Empty, error) {
		dir, err := p.Checkout(q)
		if err == nil {
			w.Watch(q, dir)
		}
		return proto.Empty{}, err
	}))
	srv.Handle("files.create", api.Func(func(_ context.Context, _ *api.Conn, q proto.CreateParams) (proto.Empty, error) {
		dir, err := p.Checkout(q.CheckoutParams)
		if err == nil {
			err = Create(dir, q.Path, q.Kind)
		}
		return proto.Empty{}, err
	}))
	srv.Handle("files.rename", api.Func(func(_ context.Context, _ *api.Conn, q proto.MoveParams) (proto.Empty, error) {
		dir, err := p.Checkout(q.CheckoutParams)
		if err == nil {
			err = Rename(dir, q.Path, q.To)
		}
		return proto.Empty{}, err
	}))
	srv.Handle("files.delete", api.Func(func(_ context.Context, _ *api.Conn, q proto.PathParams) (proto.Empty, error) {
		dir, err := p.Checkout(q.CheckoutParams)
		if err == nil {
			err = Delete(dir, q.Path)
		}
		return proto.Empty{}, err
	}))
	return w
}

// Receive reads an upload that was announced as size bytes. It reads to the
// client's close, and refuses more or fewer bytes.
func Receive(r io.Reader, size int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, size+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) != size {
		return nil, api.Errorf(proto.CodeInvalid, "the upload is not the size it was announced as")
	}
	return data, nil
}
