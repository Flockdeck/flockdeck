package files

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

const (
	maxEntries = 20000
	// maxTreeBytes keeps a directory's listing inside one control message.
	maxTreeBytes = 900 << 10
	maxLinkHops  = 20
)

// writes is held across the check of a file's version and its replacement, so
// two saves of one file cannot both pass the check.
var writes sync.Mutex

// clean turns a client's path into a local one. The empty path is the checkout
// itself.
func clean(p string) (string, error) {
	if p == "" {
		return ".", nil
	}
	c := path.Clean(p)
	if strings.Contains(p, `\`) || strings.ContainsRune(p, 0) || path.IsAbs(p) || !filepath.IsLocal(filepath.FromSlash(c)) {
		return "", api.Errorf(proto.CodeInvalid, "that path is not inside the project")
	}
	if filepath.Separator == '\\' && strings.Contains(c, ":") {
		return "", api.Errorf(proto.CodeInvalid, "a name cannot contain a colon")
	}
	return filepath.FromSlash(c), nil
}

// cleanChange is clean for a path that is to be changed: not the checkout
// itself and nothing of git's own. Windows ignores trailing dots and spaces.
func cleanChange(p string) (string, error) {
	c, err := clean(p)
	if err != nil {
		return "", err
	}
	if c == "." {
		return "", api.Errorf(proto.CodeInvalid, "name a file or folder in the project")
	}
	for _, part := range strings.Split(filepath.ToSlash(c), "/") {
		part = strings.TrimRight(part, ". ")
		if strings.EqualFold(part, ".git") || strings.EqualFold(part, "git~1") {
			return "", api.Errorf(proto.CodeInvalid, "git's own files cannot be changed here")
		}
	}
	return c, nil
}

// guardGit refuses a change whose path reaches git's own files through a link
// to a folder: every component is resolved before the names are looked at. With
// last false the final component is not followed, as for what removes or moves a
// link itself.
func guardGit(root *os.Root, c string, last bool) error {
	base, err := filepath.Abs(root.Name())
	if err != nil {
		return err
	}
	parts := strings.Split(filepath.ToSlash(c), "/")
	done := "."
	for hops := 0; len(parts) > 0; {
		next := filepath.Join(done, parts[0])
		parts = parts[1:]
		fi, err := root.Lstat(next)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			done = next
		case err != nil:
			return err
		// Windows reports a junction as irregular.
		case fi.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 && (last || len(parts) > 0):
			to, err := root.Readlink(next)
			if err != nil {
				return err
			}
			if hops++; hops > maxLinkHops {
				return api.Errorf(proto.CodeInvalid, "too many links")
			}
			if filepath.IsAbs(to) {
				to, err = filepath.Rel(base, to)
			} else {
				to = filepath.Join(done, to)
			}
			if err != nil || !filepath.IsLocal(to) {
				return api.Errorf(proto.CodeInvalid, "that link leads outside the project")
			}
			parts = append(strings.Split(filepath.ToSlash(to), "/"), parts...)
			done = "."
		default:
			done = next
		}
		if done != "." {
			if _, err := cleanChange(filepath.ToSlash(done)); err != nil {
				return err
			}
		}
	}
	return nil
}

// fsError turns an error of the file system into one for the client. os.Root
// refuses a symlink or junction that leads outside.
func fsError(err error) error {
	var coded *proto.Error
	switch {
	case err == nil || errors.As(err, &coded):
		return err
	case errors.Is(err, fs.ErrNotExist):
		return api.Errorf(proto.CodeNotFound, "there is nothing at that path")
	case errors.Is(err, fs.ErrExist):
		return api.Errorf(proto.CodeConflict, "something with that name already exists")
	case errors.Is(err, fs.ErrPermission):
		return api.Errorf(proto.CodeInvalid, "permission denied")
	case strings.Contains(err.Error(), "escapes from parent"):
		return api.Errorf(proto.CodeInvalid, "that path leads outside the project")
	}
	return err
}

// within runs f on the checkout at dir with every access confined to it.
func within(dir string, f func(*os.Root) error) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fsError(err)
	}
	defer root.Close()
	return fsError(f(root))
}

// Tree lists one directory, folders first. Git's own folder is left out.
func Tree(dir, p string) (proto.TreeResult, error) {
	res := proto.TreeResult{Entries: []proto.Entry{}}
	c, err := clean(p)
	if err != nil {
		return res, err
	}
	if err := refuse(dir, c); err != nil {
		return res, err
	}
	hidden := newShield(dir)
	err = within(dir, func(root *os.Root) error {
		f, err := root.Open(c)
		if err != nil {
			return err
		}
		defer f.Close()
		if fi, err := f.Stat(); err != nil || !fi.IsDir() {
			return api.Errorf(proto.CodeInvalid, "that is not a folder")
		}
		all, err := f.ReadDir(-1)
		if err != nil {
			return err
		}
		slices.SortFunc(all, func(a, b fs.DirEntry) int {
			if a.IsDir() != b.IsDir() {
				if a.IsDir() {
					return -1
				}
				return 1
			}
			if n := strings.Compare(strings.ToLower(a.Name()), strings.ToLower(b.Name())); n != 0 {
				return n
			}
			return strings.Compare(a.Name(), b.Name())
		})
		size := 0
		for _, d := range all {
			if isGitName(d.Name()) || hidden.hides(filepath.Join(c, d.Name())) {
				continue
			}
			size += len(d.Name()) + 48
			if len(res.Entries) == maxEntries || size > maxTreeBytes {
				res.Truncated = true
				break
			}
			e := proto.Entry{Name: d.Name(), Kind: proto.KindFile}
			switch {
			case d.Type()&fs.ModeSymlink != 0:
				e.Kind = proto.KindSymlink
			// Windows reports a junction as irregular. Other reparse points are
			// irregular too, and only a link can be read as one.
			case d.Type()&fs.ModeIrregular != 0 && readsAsLink(root, filepath.Join(c, d.Name())):
				e.Kind = proto.KindSymlink
			case d.IsDir():
				e.Kind = proto.KindDir
			default:
				if fi, err := d.Info(); err == nil {
					e.Size = fi.Size()
				}
			}
			res.Entries = append(res.Entries, e)
		}
		return nil
	})
	return res, err
}

func readsAsLink(root *os.Root, name string) bool {
	_, err := root.Readlink(name)
	return err == nil
}

// Version identifies a file's contents.
func Version(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func readRegular(root *os.Root, c string) ([]byte, error) {
	// Stat first: opening a pipe would wait for its writer.
	fi, err := root.Stat(c)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, api.Errorf(proto.CodeInvalid, "that is not a file")
	}
	f, err := root.Open(c)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, proto.MaxFileSize+1))
	if err == nil && len(b) > proto.MaxFileSize {
		err = api.Errorf(proto.CodeTooLarge, "the file is over %d MB", proto.MaxFileSize>>20)
	}
	return b, err
}

// Read returns a file's contents and version.
func Read(dir, p string) ([]byte, string, error) {
	c, err := clean(p)
	if err != nil {
		return nil, "", err
	}
	if err := refuse(dir, c); err != nil {
		return nil, "", err
	}
	var b []byte
	err = within(dir, func(root *os.Root) error {
		b, err = readRegular(root, c)
		return err
	})
	if err != nil {
		return nil, "", err
	}
	return b, Version(b), nil
}

// Size is the size of the file at p, for reserving room before Read.
func Size(dir, p string) (int64, error) {
	c, err := clean(p)
	if err != nil {
		return 0, err
	}
	if err := refuse(dir, c); err != nil {
		return 0, err
	}
	var n int64
	err = within(dir, func(root *os.Root) error {
		fi, err := root.Stat(c)
		if err != nil {
			return err
		}
		n = min(fi.Size(), proto.MaxFileSize)
		return nil
	})
	return n, err
}

// followLinks returns what a save to c should replace, so that saving through a
// symlink changes the file and leaves the link.
func followLinks(root *os.Root, c string) (string, error) {
	for range maxLinkHops {
		fi, err := root.Lstat(c)
		if errors.Is(err, fs.ErrNotExist) {
			return c, nil
		}
		if err != nil {
			return "", err
		}
		if fi.Mode()&fs.ModeSymlink == 0 {
			return c, nil
		}
		to, err := root.Readlink(c)
		if err != nil {
			return "", err
		}
		next := filepath.Join(filepath.Dir(c), to)
		if filepath.IsAbs(to) || !filepath.IsLocal(next) {
			return "", api.Errorf(proto.CodeInvalid, "that link leads outside the project")
		}
		c = next
	}
	return "", api.Errorf(proto.CodeInvalid, "too many links")
}

// Write saves data if the file is still at version expected. An empty expected
// means the file must not exist yet.
func Write(dir, p, expected string, data []byte) error {
	c, err := cleanChange(p)
	if err != nil {
		return err
	}
	if len(data) > proto.MaxFileSize {
		return api.Errorf(proto.CodeTooLarge, "the file is over %d MB", proto.MaxFileSize>>20)
	}
	if err := refuse(dir, c); err != nil {
		return err
	}
	writes.Lock()
	defer writes.Unlock()
	return within(dir, func(root *os.Root) error {
		target, err := followLinks(root, c)
		if err != nil {
			return err
		}
		if err := guardGit(root, c, true); err != nil {
			return err
		}
		mode := fs.FileMode(0o644)
		fi, err := root.Stat(target)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			if expected != "" {
				return api.Errorf(proto.CodeConflict, "the file was deleted on disk")
			}
		case err != nil:
			return err
		case expected == "":
			return api.Errorf(proto.CodeConflict, "something with that name already exists")
		default:
			mode = fi.Mode().Perm()
			now, err := readRegular(root, target)
			if err != nil {
				return err
			}
			if Version(now) != expected {
				return api.Errorf(proto.CodeConflict, "the file changed on disk")
			}
		}
		return replace(root, target, data, mode)
	})
}

// replace writes data beside the target and renames it over, so a reader sees
// the old file or the new one.
func replace(root *os.Root, target string, data []byte, mode fs.FileMode) (err error) {
	var r [6]byte
	if _, err := rand.Read(r[:]); err != nil {
		return err
	}
	tmp := filepath.Join(filepath.Dir(target), ".flockdeck-save-"+hex.EncodeToString(r[:]))
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = root.Remove(tmp)
		}
	}()
	_, err = f.Write(data)
	if err == nil {
		err = f.Chmod(mode) // the umask applied to the mode above
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	// Windows refuses while a scanner or indexer has the target open.
	for wait := time.Millisecond; ; wait *= 2 {
		err = root.Rename(tmp, target)
		if err == nil || runtime.GOOS != "windows" || wait > 500*time.Millisecond {
			return err
		}
		time.Sleep(wait)
	}
}

// Create makes an empty file or a folder.
func Create(dir, p string, kind proto.EntryKind) error {
	c, err := cleanChange(p)
	if err != nil {
		return err
	}
	if err := refuse(dir, c); err != nil {
		return err
	}
	switch kind {
	case proto.KindDir:
		return within(dir, func(root *os.Root) error {
			if err := guardGit(root, c, false); err != nil {
				return err
			}
			return root.Mkdir(c, 0o755)
		})
	case proto.KindFile:
		return within(dir, func(root *os.Root) error {
			if err := guardGit(root, c, false); err != nil {
				return err
			}
			f, err := root.OpenFile(c, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
			if err != nil {
				return err
			}
			return f.Close()
		})
	}
	return api.Errorf(proto.CodeInvalid, "only a file or a folder can be created")
}

// Rename moves a file or folder inside the checkout, never over another.
func Rename(dir, from, to string) error {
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
	// The system's own answer to this is "The parameter is incorrect".
	if rel, err := filepath.Rel(a, b); err == nil && rel != "." && filepath.IsLocal(rel) {
		return api.Errorf(proto.CodeInvalid, "a folder cannot be moved into itself")
	}
	writes.Lock()
	defer writes.Unlock()
	return within(dir, func(root *os.Root) error {
		for _, p := range []string{a, b} {
			if err := guardGit(root, p, false); err != nil {
				return err
			}
		}
		src, err := root.Lstat(a)
		if err != nil {
			return err
		}
		dst, err := root.Lstat(b)
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			return err
		// A change of case only, where the file system ignores case.
		case !(strings.EqualFold(a, b) && os.SameFile(src, dst)):
			return api.Errorf(proto.CodeConflict, "something with that name already exists")
		}
		return root.Rename(a, b)
	})
}

// Delete removes a file, or a folder with what is in it. A link is removed, not
// followed.
func Delete(dir, p string) error {
	c, err := cleanChange(p)
	if err != nil {
		return err
	}
	if err := refuse(dir, c); err != nil {
		return err
	}
	if holds(filepath.Join(dir, c)) {
		return errProtected
	}
	return within(dir, func(root *os.Root) error {
		if err := guardGit(root, c, false); err != nil {
			return err
		}
		if _, err := root.Lstat(c); err != nil {
			return err
		}
		return root.RemoveAll(c)
	})
}
