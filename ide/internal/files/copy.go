package files

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

// copied is one thing a copy makes, relative to the copy's source, with a
// file's size when planned.
type copied struct {
	rel  string
	dir  bool
	mode fs.FileMode
	size int64
}

var errNotPlain = func(p string) error {
	return api.Errorf(proto.CodeInvalid, "%s is a link or a special file, which is not copied", p)
}

// Copy copies a file or folder inside the checkout to a place where nothing
// is, with a folder's contents. Git's own folders inside it are left out. A
// link is refused, since a copy could not say whether to copy the link or what
// it leads to. At most proto.MaxCopyFiles things and proto.MaxCopySize bytes
// are copied; a copy that fails part way is taken away again.
func Copy(dir, from, to string) error {
	a, err := cleanChange(from)
	if err != nil {
		return err
	}
	b, err := cleanChange(to)
	if err != nil {
		return err
	}
	if err := refuse(dir, a, b); err != nil {
		return err
	}
	if holds(filepath.Join(dir, a)) {
		return errProtected
	}
	if intoItself(a, b) {
		return api.Errorf(proto.CodeInvalid, "a folder cannot be copied into itself")
	}
	writes.Lock()
	defer writes.Unlock()
	return within(dir, func(root *os.Root) error {
		a, err := guardGit(root, dir, a, false)
		if err != nil {
			return err
		}
		b, err := guardGit(root, dir, b, false)
		if err != nil {
			return err
		}
		if intoItself(a, b) {
			return api.Errorf(proto.CodeInvalid, "a folder cannot be copied into itself")
		}
		// The source itself is not followed: a link there could lead into
		// git's own folder, whose files would be copied out as plain ones.
		src, err := root.Lstat(a)
		if err != nil {
			return fsError(err)
		}
		if !src.IsDir() && !src.Mode().IsRegular() {
			return errNotPlain(filepath.ToSlash(a))
		}
		if _, err := root.Lstat(b); !errors.Is(err, fs.ErrNotExist) {
			if err != nil {
				return err
			}
			return api.Errorf(proto.CodeConflict, "something with that name already exists")
		}
		plan, err := copyPlan(root, a)
		if err != nil {
			return err
		}
		if err := copyAll(root, a, b, plan); err != nil {
			_ = root.RemoveAll(b)
			return err
		}
		return nil
	})
}

// copyPlan lists what copying from makes, refusing links and a copy over the
// limits, before anything is written.
func copyPlan(root *os.Root, from string) ([]copied, error) {
	var plan []copied
	var size int64
	err := walkTree(root, from, func(rel string, d fs.DirEntry, info fs.FileInfo) error {
		if !d.IsDir() && !info.Mode().IsRegular() {
			return errNotPlain(path.Join(filepath.ToSlash(from), rel))
		}
		if len(plan) == proto.MaxCopyFiles {
			return api.Errorf(proto.CodeTooLarge, "a copy is at most %d files and folders", proto.MaxCopyFiles)
		}
		if size += info.Size(); size > proto.MaxCopySize {
			return api.Errorf(proto.CodeTooLarge, "a copy is at most %d MB", proto.MaxCopySize>>20)
		}
		plan = append(plan, copied{rel: rel, dir: d.IsDir(), mode: info.Mode().Perm(), size: info.Size()})
		return nil
	})
	return plan, fsError(err)
}

// walkTree calls visit for from and everything under it, with its path
// relative to from, "" for from itself. Git's own folders under it are left
// out, and links are not followed.
func walkTree(root *os.Root, from string, visit func(rel string, d fs.DirEntry, info fs.FileInfo) error) error {
	base := filepath.ToSlash(from)
	return fs.WalkDir(root.FS(), base, func(at string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := relTo(base, at)
		if rel != "" && gitPart(d.Name()) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		return visit(rel, d, info)
	})
}

// relTo is at relative to base, "" for base itself.
func relTo(base, at string) string {
	switch {
	case at == base:
		return ""
	case base == ".":
		return at
	}
	return at[len(base)+1:]
}

func copyAll(root *os.Root, from, to string, plan []copied) error {
	for _, c := range plan {
		src, dst := filepath.Join(from, filepath.FromSlash(c.rel)), filepath.Join(to, filepath.FromSlash(c.rel))
		var err error
		if c.dir {
			err = root.Mkdir(dst, 0o755)
		} else {
			err = copyFile(root, src, dst, c)
		}
		if err != nil {
			return fsError(err)
		}
	}
	return nil
}

// copyFile copies one planned file. What is there now must still be a plain
// file no larger than planned: it may have changed since, and a FIFO would
// block the copy while it holds the write lock. It is opened without
// waiting, so a FIFO swapped in is seen by its Stat, not waited on.
func copyFile(root *os.Root, from, to string, c copied) error {
	in, err := root.OpenFile(from, os.O_RDONLY|openNoWait, 0)
	if err != nil {
		return err
	}
	defer in.Close()
	if fi, err := in.Stat(); err != nil || !fi.Mode().IsRegular() {
		return errNotPlain(filepath.ToSlash(from))
	}
	out, err := root.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, c.mode)
	if err != nil {
		return err
	}
	n, err := io.Copy(out, io.LimitReader(in, c.size+1))
	if err == nil && n > c.size {
		err = api.Errorf(proto.CodeConflict, "%s grew while it was being copied", filepath.ToSlash(from))
	}
	if err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// Under lists the files at p, which is one file or a folder, as paths of the
// checkout: at most limit of them, leaving out git's own folders and links.
// It is what local history keeps before a move or delete, and after a copy.
func Under(dir, p string, limit int) []string {
	c, err := Clean(p)
	if err != nil {
		return nil
	}
	var out []string
	_ = within(dir, func(root *os.Root) error {
		return fs.WalkDir(root.FS(), filepath.ToSlash(c), func(at string, d fs.DirEntry, err error) error {
			switch {
			case err != nil:
				return nil
			case at != filepath.ToSlash(c) && gitPart(d.Name()):
				if d.IsDir() {
					return fs.SkipDir
				}
			case len(out) == limit:
				return fs.SkipAll
			case d.Type().IsRegular():
				out = append(out, at)
			}
			return nil
		})
	})
	return out
}
