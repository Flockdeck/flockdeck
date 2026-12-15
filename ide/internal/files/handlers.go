package files

import (
	"context"
	"errors"
	"io"
	"path"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

// readFile is Read, replaced by a test.
var readFile = Read

// History keeps earlier versions of files: before a save, rename or delete
// replaces them, after a save, and whenever the watcher sees them change.
type History interface {
	Record(dir, rel string, by proto.HistoryAuthor)
	RecordAll(dir string, rels []string, by proto.HistoryAuthor)
	Changed(dir string, rels []string)
	// Keeping returns a Keep for rels, which records the bytes it is given.
	Keeping(dir string, rels []string) func(rel string, data []byte, by proto.HistoryAuthor) string
}

type noHistory struct{}

func (noHistory) Record(string, string, proto.HistoryAuthor)      {}
func (noHistory) RecordAll(string, []string, proto.HistoryAuthor) {}
func (noHistory) Changed(string, []string)                        {}
func (noHistory) Keeping(string, []string) func(string, []byte, proto.HistoryAuthor) string {
	return nil
}

// maxKept bounds how many files of a folder local history keeps before it is
// moved or deleted, or after it is copied.
const maxKept = 2000

// Register adds the projects and files methods to srv. The returned watcher
// reports files.changed once its Run is called. h may be nil.
func Register(srv *api.Server, p *Projects, h History) *Watcher {
	if h == nil {
		h = noHistory{}
	}
	keepOpened := newOpened(h)
	w := NewWatcher(func(e proto.FilesChanged) {
		srv.Broadcast("files.changed", e)
		if dir, err := p.Checkout(e.CheckoutParams); err == nil {
			h.Changed(dir, e.Paths)
		}
	})

	srv.Handle("projects.list", api.Func(func(context.Context, *api.Conn, proto.Empty) (proto.ProjectList, error) {
		return proto.ProjectList{Projects: p.List()}, nil
	}))
	srv.Handle("projects.closed", api.Func(func(context.Context, *api.Conn, proto.Empty) (proto.ProjectList, error) {
		return proto.ProjectList{Projects: p.Closed()}, nil
	}))
	srv.Handle("projects.open", api.Func(func(_ context.Context, _ *api.Conn, q proto.ProjectOpenParams) (proto.Project, error) {
		return p.Open(q.Path)
	}))
	srv.Handle("files.browse", api.Func(func(_ context.Context, _ *api.Conn, q proto.BrowseParams) (proto.BrowseResult, error) {
		return Browse(q.Path)
	}))
	srv.Handle("projects.rename", api.Func(func(_ context.Context, _ *api.Conn, q proto.RenameParams) (proto.Project, error) {
		return p.Rename(q.ID, q.Name)
	}))
	srv.Handle("projects.setPullMode", api.Func(func(_ context.Context, _ *api.Conn, q proto.PullModeParams) (proto.Project, error) {
		return p.SetPullMode(q.ProjectID, q.Mode)
	}))
	srv.Handle("projects.setRerunOnSave", api.Func(func(_ context.Context, _ *api.Conn, q proto.RerunOnSaveParams) (proto.Project, error) {
		return p.SetRerunOnSave(q.ProjectID, q.On)
	}))
	srv.Handle("projects.setFormatOnSave", api.Func(func(_ context.Context, _ *api.Conn, q proto.FormatOnSaveParams) (proto.Project, error) {
		return p.SetFormatOnSave(q.ProjectID, q.On)
	}))
	srv.Handle("projects.close", api.Func(func(_ context.Context, _ *api.Conn, q proto.IDParams) (proto.Empty, error) {
		err := p.Close(q.ID)
		if err == nil {
			w.Forget(q.ID)
		}
		return proto.Empty{}, err
	}))

	srv.Handle("files.tree", api.Func(func(_ context.Context, c *api.Conn, q proto.PathParams) (proto.TreeResult, error) {
		dir, err := p.folderFor(c, q.CheckoutParams)
		if err == nil {
			err = MayRead(c, dir, q.Path)
		}
		if err != nil {
			return proto.TreeResult{}, err
		}
		res, err := Tree(dir, q.Path)
		if err == nil {
			w.Seen(q.CheckoutParams, path.Clean(q.Path))
		}
		return res, err
	}))
	srv.Handle("files.names", api.Func(func(ctx context.Context, c *api.Conn, q proto.CheckoutParams) (proto.NamesResult, error) {
		dir, err := p.folderFor(c, q)
		if err == nil {
			err = MayRead(c, dir, "")
		}
		if err != nil {
			return proto.NamesResult{}, err
		}
		release, err := c.Reserve(maxLsFiles)
		if err != nil {
			return proto.NamesResult{}, err
		}
		defer release()
		return Names(ctx, dir, watchSkips(c, dir)...)
	}))

	read := api.Func(func(ctx context.Context, c *api.Conn, q proto.ReadParams) (proto.ReadResult, error) {
		dir, err := p.folderFor(c, q.CheckoutParams)
		if err != nil {
			return proto.ReadResult{}, err
		}
		if err := MayRead(c, dir, q.Path); err != nil {
			return proto.ReadResult{}, err
		}
		// Reserved before the file is read, and again if it grew.
		size, err := Size(dir, q.Path)
		if err != nil {
			return proto.ReadResult{}, err
		}
		release, err := c.Reserve(size)
		if err != nil {
			return proto.ReadResult{}, err
		}
		opened := false
		defer func() {
			if !opened {
				release()
			}
		}()
		data, version, err := readFile(dir, q.Path)
		if err != nil {
			return proto.ReadResult{}, err
		}
		if grown := int64(len(data)) - size; grown > 0 {
			// Refused, the first is released on the way out.
			more, err := c.Reserve(grown)
			if err != nil {
				return proto.ReadResult{}, err
			}
			first := release
			release = func() { first(); more() }
		}
		w.Seen(q.CheckoutParams, path.Dir(path.Clean(q.Path)))
		// A file opened is kept as it is, so its first change can be undone.
		keepOpened.add(dir, path.Clean(q.Path))
		// The client has these bytes: a reconnect reads every open file again.
		if q.Have != "" && q.Have == version {
			return proto.ReadResult{Version: version, Size: int64(len(data)), Same: true}, nil
		}
		id, err := c.Stream(ctx, func(s *api.Stream) error {
			// A client that resets the stream has stopped wanting it.
			_, _ = s.Write(data)
			return nil
		}, release)
		opened = err == nil
		return proto.ReadResult{Stream: id, Version: version, Size: int64(len(data))}, err
	})
	srv.Handle("files.read", read)
	srv.Handle("files.download", read)

	write := api.Func(func(ctx context.Context, c *api.Conn, q proto.WriteParams) (proto.StreamResult, error) {
		dir, err := p.folderFor(c, q.CheckoutParams)
		if err != nil {
			return proto.StreamResult{}, err
		}
		if _, err := cleanChange(q.Path); err != nil {
			return proto.StreamResult{}, err
		}
		if q.Size < 0 || q.Size > proto.MaxFileSize {
			return proto.StreamResult{}, api.Errorf(proto.CodeTooLarge, "the file is over %d MB", proto.MaxFileSize>>20)
		}
		release, err := c.Reserve(q.Size)
		if err != nil {
			return proto.StreamResult{}, err
		}
		id, err := c.Stream(ctx, func(s *api.Stream) error {
			data, err := Receive(s, q.Size)
			if err != nil {
				return err
			}
			at := path.Clean(q.Path)
			h.Record(dir, at, proto.HistoryAuthor{})
			if err := Write(dir, q.Path, q.ExpectedVersion, data); err != nil {
				return err
			}
			h.Record(dir, at, proto.HistoryAuthor{Kind: proto.AuthorYou})
			return nil
		}, release)
		if err != nil {
			release()
		}
		return proto.StreamResult{Stream: id}, err
	})
	srv.Handle("files.write", write)
	srv.Handle("files.upload", write)

	srv.Handle("files.find", api.Func(func(ctx context.Context, c *api.Conn, q proto.FindParams) (proto.StreamResult, error) {
		dir, err := p.folderFor(c, q.CheckoutParams)
		if err == nil {
			err = MayRead(c, dir, "")
		}
		if err != nil {
			return proto.StreamResult{}, err
		}
		skip := watchSkips(c, dir)
		// git's list of the files is held while the stream runs.
		release, err := c.Reserve(maxLsFiles)
		if err != nil {
			return proto.StreamResult{}, err
		}
		id, err := c.Stream(ctx, func(s *api.Stream) error {
			err := Find(s.Context(), dir, q.Query, s, skip...)
			if errors.Is(err, context.Canceled) {
				return nil
			}
			return err
		}, release)
		if err != nil {
			release()
		}
		return proto.StreamResult{Stream: id}, err
	}))

	srv.Handle("files.search", api.Func(func(ctx context.Context, c *api.Conn, q proto.SearchParams) (proto.StreamResult, error) {
		dir, err := p.folderFor(c, q.CheckoutParams)
		if err != nil {
			return proto.StreamResult{}, err
		}
		return streamSearch(ctx, c, dir, QueryOf(q))
	}))

	srv.Handle("files.replacePreview", api.Func(func(ctx context.Context, _ *api.Conn, q proto.ReplacePreviewParams) (proto.ReplacePreview, error) {
		dir, err := p.Folder(q.CheckoutParams)
		if err != nil {
			return proto.ReplacePreview{}, err
		}
		return PreviewReplace(ctx, dir, ReplacementOf(q))
	}))
	srv.Handle("files.replace", api.Func(func(ctx context.Context, _ *api.Conn, q proto.ReplaceParams) (proto.ReplaceResult, error) {
		dir, err := p.Folder(q.CheckoutParams)
		if err != nil {
			return proto.ReplaceResult{}, err
		}
		// Local history keeps each file before and after, as a save does, and
		// the result names both, so that the window can undo the replace
		// while the file is still as the replace left it.
		var picked []string
		for _, f := range q.Files {
			if _, err := cleanChange(f.Path); err == nil {
				picked = append(picked, path.Clean(f.Path))
			}
		}
		return Replace(ctx, dir, ReplacementOf(q.ReplacePreviewParams), q.Files, h.Keeping(dir, picked))
	}))

	srv.Handle("files.watch", api.Func(func(_ context.Context, c *api.Conn, q proto.CheckoutParams) (proto.Empty, error) {
		dir, err := p.folderFor(c, q)
		if err == nil {
			w.Watch(q, dir, c.Context())
		}
		return proto.Empty{}, err
	}))
	// keep has local history keep the files at a path, so that a move,
	// delete or copy of a folder can be undone file by file.
	keep := func(dir, at string, by proto.HistoryAuthor) { h.RecordAll(dir, Under(dir, at, maxKept), by) }
	you := proto.HistoryAuthor{Kind: proto.AuthorYou}
	srv.Handle("files.create", api.Func(func(_ context.Context, _ *api.Conn, q proto.CreateParams) (proto.Empty, error) {
		dir, err := p.Folder(q.CheckoutParams)
		if err == nil {
			err = Create(dir, q.Path, q.Kind, []byte(q.Content))
		}
		if err == nil && q.Content != "" {
			h.Record(dir, path.Clean(q.Path), you)
		}
		return proto.Empty{}, err
	}))
	srv.Handle("files.rename", api.Func(func(_ context.Context, _ *api.Conn, q proto.MoveParams) (proto.Empty, error) {
		dir, err := p.Folder(q.CheckoutParams)
		if err == nil {
			keep(dir, q.Path, proto.HistoryAuthor{})
			err = Rename(dir, q.Path, q.To)
		}
		if err == nil {
			keep(dir, q.To, you)
		}
		return proto.Empty{}, err
	}))
	srv.Handle("files.compareFolders", api.Func(func(_ context.Context, _ *api.Conn, q proto.MoveParams) (proto.FolderDiff, error) {
		dir, err := p.Folder(q.CheckoutParams)
		if err != nil {
			return proto.FolderDiff{}, err
		}
		return CompareFolders(dir, q.Path, q.To)
	}))
	srv.Handle("files.copy", api.Func(func(_ context.Context, _ *api.Conn, q proto.MoveParams) (proto.Empty, error) {
		dir, err := p.Folder(q.CheckoutParams)
		if err == nil {
			err = Copy(dir, q.Path, q.To)
		}
		if err == nil {
			keep(dir, q.To, you)
		}
		return proto.Empty{}, err
	}))
	srv.Handle("files.delete", api.Func(func(_ context.Context, _ *api.Conn, q proto.PathParams) (proto.Empty, error) {
		dir, err := p.Folder(q.CheckoutParams)
		if err == nil {
			keep(dir, q.Path, proto.HistoryAuthor{})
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
		return nil, api.Errorf(proto.CodeInvalid, "the upload size does not match")
	}
	return data, nil
}

// streamSearch answers a search of the checkout at dir with a stream of its
// hits, as files.search does.
func streamSearch(ctx context.Context, c *api.Conn, dir string, q Query) (proto.StreamResult, error) {
	// A pattern that is not valid is said at once, not in the stream.
	if _, err := compile(q); err != nil {
		return proto.StreamResult{}, err
	}
	if err := MayRead(c, dir, ""); err != nil {
		return proto.StreamResult{}, err
	}
	skip := watchSkips(c, dir)
	// A search holds the file it is on for as long as its reader is slow.
	release, err := c.Reserve(proto.MaxFileSize)
	if err != nil {
		return proto.StreamResult{}, err
	}
	id, err := c.Stream(ctx, func(s *api.Stream) error {
		err := Search(s.Context(), dir, q, s, skip...)
		if errors.Is(err, context.Canceled) {
			return nil
		}
		return err
	}, release)
	if err != nil {
		release()
	}
	return proto.StreamResult{Stream: id}, err
}
