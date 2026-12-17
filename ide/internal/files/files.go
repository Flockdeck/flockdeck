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
	"unicode/utf8"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/diskfile"
	"github.com/jmwri/flockdeck/internal/heldfile"
)

const (
	maxEntries = 20000
	// maxTreeBytes keeps a directory's listing inside one control message.
	maxTreeBytes = 900 << 10
	maxLinkHops  = 20
)

// writes is held across the check of a file's version and its replacement, so
// two saves of one file cannot both pass the check, and by a delete, so that it
// cannot land between them and have the save bring the file back.
var writes sync.Mutex

// NotUTF8 says whether a path from the window may stand for a name that is
// not UTF-8. Names are sent as JSON text, where such bytes become U+FFFD, so
// a path holding U+FFFD may name a different file from the one shown: when
// both exist, an action would reach the wrong one. Such a path is refused.
func NotUTF8(p string) bool {
	return !utf8.ValidString(p) || strings.ContainsRune(p, utf8.RuneError)
}

// NotUTF8Message is what a refusal for NotUTF8 says.
const NotUTF8Message = "this name has characters that are not UTF-8, so Flockdeck cannot tell it from another; rename it in a terminal"

// Clean turns a client's path into a local one. The empty path is the checkout
// itself.
func Clean(p string) (string, error) {
	if p == "" {
		return ".", nil
	}
	if NotUTF8(p) {
		return "", api.Errorf(proto.CodeInvalid, NotUTF8Message)
	}
	c := path.Clean(p)
	if err := reservedName(p, c); err != nil {
		return "", err
	}
	if strings.Contains(p, `\`) || strings.ContainsRune(p, 0) || path.IsAbs(p) || !filepath.IsLocal(filepath.FromSlash(c)) {
		return "", api.Errorf(proto.CodeInvalid, "that path is not inside the project")
	}
	if filepath.Separator == '\\' && strings.Contains(c, ":") {
		return "", api.Errorf(proto.CodeInvalid, "a name cannot contain a colon")
	}
	// Windows has no file by such a name, and says so with an error that is
	// not "nothing there".
	if filepath.Separator == '\\' && strings.ContainsFunc(c, func(r rune) bool { return r < ' ' || strings.ContainsRune(`<>"|?*`, r) }) {
		return "", api.Errorf(proto.CodeInvalid, `a name cannot contain < > " | ? * or a control character`)
	}
	// Windows drops a trailing dot or space: "a.txt." would be a.txt.
	if filepath.Separator == '\\' && c != "." {
		for part := range strings.SplitSeq(c, "/") {
			if strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") {
				return "", api.Errorf(proto.CodeInvalid, "a name cannot end in a dot or a space")
			}
		}
	}
	return filepath.FromSlash(c), nil
}

// reservedName refuses, on Windows, a path c, cleaned from p, with a name
// Windows keeps for a device, such as CON or NUL: one that would otherwise be
// refused as outside the project, which says the wrong thing.
func reservedName(p, c string) error {
	if filepath.Separator != '\\' || strings.ContainsAny(p, `\:`) || path.IsAbs(p) {
		return nil
	}
	for part := range strings.SplitSeq(c, "/") {
		if part != "." && part != ".." && !filepath.IsLocal(part) {
			return api.Errorf(proto.CodeInvalid, "Windows keeps the name %s for a device", part)
		}
	}
	return nil
}

// cleanChange is Clean for a path that is to be changed: not the checkout
// itself and nothing of git's own. Windows ignores trailing dots and spaces.
func cleanChange(p string) (string, error) {
	c, err := Clean(p)
	if err != nil {
		return "", err
	}
	if c == "." {
		return "", api.Errorf(proto.CodeInvalid, "name a file or folder in the project")
	}
	if slices.ContainsFunc(strings.Split(filepath.ToSlash(c), "/"), gitPart) {
		return "", api.Errorf(proto.CodeInvalid, "git's own files cannot be changed here")
	}
	return c, nil
}

// gitPart reports whether one name of a path is git's own folder, as any
// system may read it: Windows ignores trailing dots and spaces, and knows the
// folder by its short name too.
func gitPart(name string) bool {
	name = strings.TrimRight(name, ". ")
	return strings.EqualFold(name, ".git") || strings.EqualFold(name, "git~1")
}

// guardGit refuses a change whose path reaches git's own files through a link
// to a folder: every component is resolved before the names are looked at. With
// last false the final component is not followed, as for what removes or moves a
// link itself. It returns the path with the links resolved, after refusing
// that path too if it is in the state directory of the checkout at dir.
func guardGit(root *os.Root, dir, c string, last bool) (string, error) {
	at, err := follow(root, c, last, true)
	if err != nil {
		return "", err
	}
	return at, refuse(dir, at)
}

// reach resolves c for reading. What a link leads to is checked as well as its
// name: the state directory is refused, and so is git's own folder when a link
// leads into it, as os.Root did before links were resolved here. git's folder
// named as itself is left to the callers' own rules.
func reach(root *os.Root, dir, c string) (string, error) {
	at, err := follow(root, c, true, false)
	if err != nil {
		return "", err
	}
	// Git's own files may be read by the owner, by name or through a link, as
	// before; a watch-only device is refused them by role on the resolved path.
	if err := refuse(dir, at); err != nil {
		return "", err
	}
	return at, nil
}

// follow resolves the links and junctions in c, refusing one that leads outside
// the checkout, and with git true also a path that reaches git's own files.
// os.Root follows no link whose target is absolute, which every junction's is,
// so what it is given is the resolved path; it still refuses one swapped in
// since.
func follow(root *os.Root, c string, last, git bool) (string, error) {
	base, err := filepath.Abs(root.Name())
	if err != nil {
		return "", err
	}
	parts := strings.Split(filepath.ToSlash(c), "/")
	done := "."
	for hops := 0; len(parts) > 0; {
		next, fi, err := lstatStored(root, done, parts[0])
		parts = parts[1:]
		var to string
		switch {
		case errors.Is(err, fs.ErrNotExist):
			// Nothing there to follow: checked by name below.
		case err != nil:
			return "", err
		// Windows reports a junction as irregular, and other reparse points
		// too, which are not links: only a link reads as one.
		case fi.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 && (last || len(parts) > 0):
			to, err = root.Readlink(next)
			if err != nil && fi.Mode()&fs.ModeSymlink != 0 {
				return "", err
			}
		}
		if to == "" {
			done = next
			if git && done != "." {
				if _, err := cleanChange(filepath.ToSlash(done)); err != nil {
					return "", err
				}
			}
			continue
		}
		if hops++; hops > maxLinkHops {
			return "", api.Errorf(proto.CodeInvalid, "too many links")
		}
		if filepath.IsAbs(to) {
			to, err = Inside(base, to)
		} else {
			to = filepath.Join(done, to)
		}
		if err != nil || !filepath.IsLocal(to) {
			return "", api.Errorf(proto.CodeInvalid, "that link leads outside the project")
		}
		parts = append(strings.Split(filepath.ToSlash(to), "/"), parts...)
		done = "."
	}
	return done, nil
}

// InDir says whether path is dir or inside it, by name only: nothing on disk is
// looked at. On Windows the names are compared without regard to case.
func InDir(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && filepath.IsLocal(rel)
}

// Inside is the absolute path to relative to the checkout at base; the result
// leads outside when it is not under it. A checkout opened through a link or
// junction, or by a short name, is found by its folder as well as its name: a
// junction inside it, or a language server, names it by the real path.
func Inside(base, to string) (string, error) {
	rel, err := filepath.Rel(base, to)
	if err == nil && filepath.IsLocal(rel) {
		return rel, nil
	}
	self, serr := os.Stat(base)
	if serr != nil {
		return rel, err
	}
	for up := to; ; {
		if fi, serr := os.Stat(up); serr == nil && os.SameFile(fi, self) {
			if r, rerr := filepath.Rel(up, to); rerr == nil && filepath.IsLocal(r) {
				return r, nil
			}
		}
		next := filepath.Dir(up)
		if next == up {
			return rel, err
		}
		up = next
	}
}

// blockedByFolderAccess says whether Windows' controlled folder access is on,
// which refuses a write to a protected folder with nothing but "access is
// denied". Replaced by tests.
var blockedByFolderAccess = folderAccessBlocks

// folderAccessFix is what a write refused while controlled folder access is on
// says to do.
const folderAccessFix = "Windows controlled folder access is on and refuses changes to protected folders such as Documents. In Windows Security, open Ransomware protection, then Allow an app through Controlled folder access, and add Flockdeck, git and Claude Code, or keep the project in a folder it does not protect."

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
		return errExists
	// Refused for a file in use: Retry has waited it out as long as it may.
	case heldfile.SharingViolation(err):
		return api.Errorf(proto.CodeConflict, "The file or folder is in use: %s. Close it or wait a moment, then try again.", heldfile.Why)
	case errors.Is(err, fs.ErrPermission) && blockedByFolderAccess():
		return api.Errorf(proto.CodeInvalid, "Flockdeck is not allowed to change that file or folder. %s", folderAccessFix)
	// Windows says access denied for a file in use as well.
	case errors.Is(err, fs.ErrPermission) && heldfile.Is(err):
		return api.Errorf(proto.CodeInvalid, "Windows refused the change: %s, or Flockdeck is not allowed to change it. Close it or check its permissions, then try again.", heldfile.Why)
	case errors.Is(err, fs.ErrPermission):
		return api.Errorf(proto.CodeInvalid, "Flockdeck is not allowed to open or change that file or folder. Check its permissions, then try again.")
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
	c, err := Clean(p)
	if err != nil {
		return res, err
	}
	if err := refuse(dir, c); err != nil {
		return res, err
	}
	hidden := newShield(dir)
	err = within(dir, func(root *os.Root) error {
		at, err := reach(root, dir, c)
		if err != nil {
			return err
		}
		f, err := root.Open(at)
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
			e := proto.Entry{Name: shown(d.Name()), Kind: proto.KindFile}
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
			if e.Kind == proto.KindSymlink && linksToFolder(root, dir, filepath.Join(c, d.Name())) {
				e.Target = proto.KindDir
			}
			res.Entries = append(res.Entries, e)
		}
		return nil
	})
	return res, err
}

// linksToFolder reports whether the link at name leads to a folder that can be
// listed: inside the checkout, and not git's own.
func linksToFolder(root *os.Root, dir, name string) bool {
	at, err := reach(root, dir, name)
	if err != nil {
		return false
	}
	fi, err := root.Stat(at)
	return err == nil && fi.IsDir() && !InGit(dir, filepath.ToSlash(at))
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

// openOnDisk opens name in root as OpenFile does, and refuses what it opened
// unless that is a file or folder on a disk. A device loses what is written to
// it and may wait on a read. Windows 10 opens a path such as nul.txt as one;
// os.Root opens names relative to the folder, where Windows maps no device
// names, so this is a second guard, on what was opened, not on its name.
func openOnDisk(root *os.Root, name string, flag int, perm fs.FileMode) (*os.File, error) {
	f, err := root.OpenFile(name, flag, perm)
	if err != nil {
		return nil, err
	}
	return keptOnDisk(f)
}

// keptOnDisk is f when it is a file or folder on a disk; otherwise it closes f
// and refuses it.
func keptOnDisk(f *os.File) (*os.File, error) {
	if !diskHandle(f) {
		f.Close()
		return nil, errDevice
	}
	return f, nil
}

var errDevice = api.Errorf(proto.CodeInvalid, "that name opens a device, not a file; rename it")

func readRegular(root *os.Root, c string) ([]byte, error) {
	// Stat first: opening a pipe would wait for its writer.
	fi, err := root.Stat(c)
	if err != nil {
		return nil, err
	}
	if !diskfile.Regular(fi, filepath.Join(root.Name(), c)) {
		return nil, api.Errorf(proto.CodeInvalid, "that is not a file")
	}
	f, err := openOnDisk(root, c, os.O_RDONLY, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if isStateFile(f) {
		return nil, errProtected
	}
	b, err := io.ReadAll(io.LimitReader(f, proto.MaxFileSize+1))
	if err == nil && len(b) > proto.MaxFileSize {
		err = api.Errorf(proto.CodeTooLarge, "the file is over %d MB", proto.MaxFileSize>>20)
	}
	return b, err
}

// Read returns a file's contents and version.
func Read(dir, p string) ([]byte, string, error) {
	c, err := Clean(p)
	if err != nil {
		return nil, "", err
	}
	if err := refuse(dir, c); err != nil {
		return nil, "", err
	}
	var b []byte
	err = within(dir, func(root *os.Root) error {
		at, err := reach(root, dir, c)
		if err != nil {
			return err
		}
		b, err = readRegular(root, at)
		return err
	})
	if err != nil {
		return nil, "", err
	}
	return b, Version(b), nil
}

// Folder is the absolute path of the folder p of the checkout at dir, with its
// links resolved. It refuses a path that leaves the checkout, one inside git's
// folder or the state directory, and one that is not a folder.
func Folder(dir, p string) (string, error) {
	c, err := Clean(p)
	if err != nil {
		return "", err
	}
	if err := refuse(dir, c); err != nil {
		return "", err
	}
	var out string
	err = within(dir, func(root *os.Root) error {
		at, err := reach(root, dir, c)
		if err != nil {
			return err
		}
		if fi, err := root.Stat(at); err != nil || !fi.IsDir() {
			return api.Errorf(proto.CodeInvalid, "%s is not a folder inside the open folder", c)
		}
		out = filepath.Join(dir, at)
		return nil
	})
	if err != nil {
		return "", err
	}
	if InGit(dir, filepath.ToSlash(c)) {
		return "", api.Errorf(proto.CodeInvalid, "a command cannot run inside .git")
	}
	return out, nil
}

// Size is the size of the file at p, for reserving room before Read.
func Size(dir, p string) (int64, error) {
	c, err := Clean(p)
	if err != nil {
		return 0, err
	}
	if err := refuse(dir, c); err != nil {
		return 0, err
	}
	var n int64
	err = within(dir, func(root *os.Root) error {
		at, err := reach(root, dir, c)
		if err != nil {
			return err
		}
		fi, err := root.Stat(at)
		if err != nil {
			return err
		}
		n = min(fi.Size(), proto.MaxFileSize)
		return nil
	})
	return n, err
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
		// Saving through a link changes the file and leaves the link.
		target, err := guardGit(root, dir, c, true)
		if err != nil {
			return err
		}
		mode := fs.FileMode(0o644)
		fi, err := root.Stat(target)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			if expected != "" {
				return api.Errorf(proto.CodeConflict, "the file was deleted on disk")
			}
			// Kept after it was deleted, a file whose folder went too was refused
			// with "there is nothing at that path".
			if folder := filepath.Dir(target); folder != "." {
				if _, err := root.Stat(folder); errors.Is(err, fs.ErrNotExist) {
					return api.Errorf(proto.CodeNotFound, "its folder %s is gone: make the folder again to save the file there", filepath.ToSlash(folder))
				}
			}
		case err != nil:
			return err
		case expected == "":
			return errExists
		default:
			mode = fi.Mode().Perm()
			// Renamed over, a read-only file was saved on Linux and macOS without
			// a word, and on Windows the save failed with "Access is denied".
			if mode&0o200 == 0 {
				return api.Errorf(proto.CodeInvalid, "the file is read-only on disk: make it writable to save it")
			}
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
	return heldfile.Retry(func() error { return root.Rename(tmp, target) })
}

// Create makes a folder, or a file that starts with content.
func Create(dir, p string, kind proto.EntryKind, content []byte) error {
	c, err := cleanChange(p)
	if err != nil {
		return err
	}
	if err := refuse(dir, c); err != nil {
		return err
	}
	if len(content) > proto.MaxNewFileContent || kind != proto.KindFile && len(content) > 0 {
		return api.Errorf(proto.CodeInvalid, "a new file can start with at most %d KB of text, and a new folder starts empty", proto.MaxNewFileContent>>10)
	}
	switch kind {
	case proto.KindDir:
		return within(dir, func(root *os.Root) error {
			at, err := guardGit(root, dir, c, false)
			if err != nil {
				return err
			}
			return root.Mkdir(at, 0o755)
		})
	case proto.KindFile:
		return within(dir, func(root *os.Root) error {
			at, err := guardGit(root, dir, c, false)
			if err != nil {
				return err
			}
			f, err := openOnDisk(root, at, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
			if err != nil {
				return err
			}
			if _, err := f.Write(content); err != nil {
				f.Close()
				return err
			}
			return f.Close()
		})
	}
	return api.Errorf(proto.CodeInvalid, "only a file or a folder can be created")
}

// errExists refuses a move or copy onto something already there.
var errExists = api.Errorf(proto.CodeConflict, "something with that name already exists")

// intoItself reports whether b is inside the folder a. The system's own answer
// to moving one there is "The parameter is incorrect". Windows and macOS take
// Foo and foo/bar to be the same folder.
func intoItself(a, b string) bool {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		a, b = strings.ToLower(a), strings.ToLower(b)
	}
	rel, err := filepath.Rel(a, b)
	return err == nil && rel != "." && filepath.IsLocal(rel)
}

// betweenPaths runs act, under the write lock, on two checkout paths that
// pass every check a move or copy needs: both clean and not protected, from
// not holding the state directory, and to not inside from. The checks are
// made again once links are resolved, since to may reach from through one.
// verb ("moved", "copied") words the refusal.
func betweenPaths(dir, from, to, verb string, act func(root *os.Root, a, b string) error) error {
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
	intoErr := api.Errorf(proto.CodeInvalid, "a folder cannot be %s into itself", verb)
	if holds(filepath.Join(dir, a)) {
		return errProtected
	}
	if intoItself(a, b) {
		return intoErr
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
		if holds(filepath.Join(dir, a)) {
			return errProtected
		}
		if intoItself(a, b) {
			return intoErr
		}
		return act(root, a, b)
	})
}

// Rename moves a file or folder inside the checkout, never over another.
func Rename(dir, from, to string) error {
	return betweenPaths(dir, from, to, "moved", func(root *os.Root, a, b string) error {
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
			return errExists
		}
		// Windows refuses while another program has the file open.
		return heldfile.Retry(func() error { return root.Rename(a, b) })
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
	writes.Lock()
	defer writes.Unlock()
	return within(dir, func(root *os.Root) error {
		at, err := guardGit(root, dir, c, false)
		if err != nil {
			return err
		}
		if _, err := root.Lstat(at); err != nil {
			return err
		}
		// Windows refuses while another program has a file open: a try
		// again goes on with what is left.
		return heldfile.Retry(func() error { return root.RemoveAll(at) })
	})
}
