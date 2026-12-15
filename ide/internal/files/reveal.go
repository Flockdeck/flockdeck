package files

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

// RegisterReveal adds files.reveal, which opens the file manager of this
// computer. local reports a caller at this computer; nobody else may.
func RegisterReveal(srv *api.Server, p *Projects, local func(context.Context) bool, show func(path string, dir bool) error) {
	srv.Handle("files.reveal", api.Func(reveal(p, local, show)))
}

func reveal(p *Projects, local func(context.Context) bool, show func(string, bool) error) func(context.Context, *api.Conn, proto.PathParams) (proto.Empty, error) {
	return func(ctx context.Context, _ *api.Conn, q proto.PathParams) (proto.Empty, error) {
		if !local(ctx) {
			return proto.Empty{}, api.Errorf(proto.CodeForbidden, "folders can only be opened from the machine itself")
		}
		root, err := p.Folder(q.CheckoutParams)
		if err != nil {
			return proto.Empty{}, err
		}
		c, err := Clean(q.Path)
		if err != nil {
			return proto.Empty{}, err
		}
		if err := refuse(root, c); err != nil {
			return proto.Empty{}, err
		}
		if InGit(root, c) {
			return proto.Empty{}, api.Errorf(proto.CodeForbidden, "git's own folder cannot be opened here")
		}
		var isDir bool
		err = within(root, func(r *os.Root) error {
			fi, err := r.Lstat(c)
			if err == nil {
				isDir = fi.IsDir()
			}
			return err
		})
		if err != nil {
			return proto.Empty{}, err
		}
		if err := show(filepath.Join(root, c), isDir); err != nil {
			return proto.Empty{}, api.Errorf(proto.CodeUnavailable, "%v", err)
		}
		return proto.Empty{}, nil
	}
}

// ShowInFolder selects path in the file manager, or opens the folder it is in
// where the file manager cannot select.
func ShowInFolder(path string, dir bool) error {
	if runtime.GOOS != "windows" && runtime.GOOS != "darwin" &&
		os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return errors.New("this machine has no screen to open a folder on")
	}
	cmd := revealCommand(path, dir)
	if err := cmd.Start(); err != nil {
		return err
	}
	// Explorer answers 1 when it worked, so the status says nothing.
	go func() { _ = cmd.Wait() }()
	return nil
}
