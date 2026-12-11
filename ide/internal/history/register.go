package history

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/proto"
)

type resolver = func(proto.CheckoutParams) (string, error)

// Register serves the history methods. A device that can only watch reads
// what it could read with files.read; only the owner restores.
func Register(srv *api.Server, b *Book, resolve resolver) {
	at := func(c *api.Conn, q proto.CheckoutParams, p string) (dir, rel string, err error) {
		if rel, err = files.Clean(p); err != nil {
			return "", "", err
		}
		if rel = filepath.ToSlash(rel); rel == "." {
			rel = ""
		}
		if dir, err = resolve(q); err != nil {
			return "", "", err
		}
		return dir, rel, files.MayRead(c, dir, rel)
	}

	srv.Handle("history.list", api.Func(func(_ context.Context, c *api.Conn, q proto.PathParams) (proto.HistoryList, error) {
		dir, rel, err := at(c, q.CheckoutParams, q.Path)
		if err != nil {
			return proto.HistoryList{}, err
		}
		out := proto.HistoryList{Entries: []proto.HistoryEntry{}}
		for _, e := range b.File(dir, rel) {
			out.Entries = append(out.Entries, e.Proto())
		}
		return out, nil
	}))

	srv.Handle("history.folder", api.Func(func(_ context.Context, c *api.Conn, q proto.PathParams) (proto.HistoryFolder, error) {
		dir, rel, err := at(c, q.CheckoutParams, q.Path)
		if err != nil {
			return proto.HistoryFolder{}, err
		}
		out := proto.HistoryFolder{Files: []proto.HistoryFile{}}
		for _, f := range b.Folder(dir, rel) {
			out.Files = append(out.Files, proto.HistoryFile{Latest: f.Latest.Proto(), Count: f.Count, Exists: f.Exists})
		}
		return out, nil
	}))

	srv.Handle("history.read", api.Func(func(ctx context.Context, c *api.Conn, q proto.HistoryParams) (proto.ReadResult, error) {
		dir, rel, err := at(c, q.CheckoutParams, q.Path)
		if err != nil {
			return proto.ReadResult{}, err
		}
		e, data, err := b.Content(dir, rel, q.ID)
		if err != nil {
			return proto.ReadResult{}, refusal(err)
		}
		release, err := c.Reserve(e.Size)
		if err != nil {
			return proto.ReadResult{}, err
		}
		id, err := c.Stream(ctx, func(s *api.Stream) error {
			_, _ = s.Write(data)
			return nil
		}, release)
		if err != nil {
			release()
		}
		return proto.ReadResult{Stream: id, Version: e.Hash, Size: int64(len(data))}, err
	}))

	srv.Handle("history.restore", api.Func(func(_ context.Context, c *api.Conn, q proto.HistoryParams) (proto.Empty, error) {
		dir, rel, err := at(c, q.CheckoutParams, q.Path)
		if err != nil {
			return proto.Empty{}, err
		}
		return proto.Empty{}, refusal(b.Restore(dir, rel, q.ID, q.While))
	}))
}

// refusal is err as a client is told it.
func refusal(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return api.Errorf(proto.CodeNotFound, "%s", err.Error())
	case errors.Is(err, ErrChanged):
		return api.Errorf(proto.CodeConflict, "%s", err.Error())
	case errors.Is(err, ErrNotKept):
		return api.Errorf(proto.CodeTooLarge, "%s", err.Error())
	}
	return err
}
