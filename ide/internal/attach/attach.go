// Package attach keeps the images a user attaches to a session. They live in
// the session's own checkout, under .flockdeck/attachments, so Claude reads
// them as files of its working folder: it is given no other folder with
// --add-dir, and so asks no trust question at start.
//
// The folder holds a .gitignore of "*", which keeps it and itself out of git
// without editing a file the repository tracks. That works the same in a
// worktree, whose .git/info/exclude is the main checkout's, and in a folder
// that is not a repository. The rest of .flockdeck, checks.json say, is the
// project's and stays as it is.
//
// The checkout is the repository's to fill, so each step to the folder must
// be a real folder and the .gitignore a real file. A link there, even one
// that stays in the checkout, could lead a write onto a file the repository
// tracks or the user keeps.
package attach

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/internal/id"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/expiry"
)

// Folder is where a checkout's uploads are, relative to it.
const Folder = ".flockdeck/attachments"

// KeepFor is how long an upload is kept.
const KeepFor = 30 * 24 * time.Hour

// ignoreAll is the .gitignore the folder holds.
const ignoreAll = "*\n"

var types = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp",
}

// sep matches the separator of a path as this system writes it, and on
// Windows the other one too.
var sep = map[bool]string{true: `[\\/]`, false: `/`}[filepath.Separator == '\\']

// An upload is a folder of 16 hex digits below Folder, so a client's name can
// neither escape nor overwrite, and the image in it.
const (
	uploadDir  = `[0-9a-f]{16}`
	uploadFile = `image-[A-Za-z0-9_-]{0,40}\.(?:png|jpe?g|gif|webp)`
)

var (
	isUploadDir = regexp.MustCompile(`^` + uploadDir + `$`)
	isUpload    = regexp.MustCompile(`^` + uploadDir + sep + uploadFile + `$`)
)

var errNotUpload = errors.New("attach: not an upload")

// Dir is the folder of a checkout's uploads.
func Dir(checkout string) string { return filepath.Join(checkout, filepath.FromSlash(Folder)) }

// Path chooses where an upload named name of size bytes will be in checkout.
func Path(checkout, name string, size int64) (string, error) {
	if err := Check(name, size); err != nil {
		return "", err
	}
	ext := strings.ToLower(filepath.Ext(name))
	base := strings.Map(func(r rune) rune {
		if r == '-' || r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			return r
		}
		return '-'
	}, strings.TrimSuffix(name, filepath.Ext(name)))
	base = base[:min(len(base), 40)]
	return filepath.Join(Dir(checkout), id.New(8), "image-"+base+ext), nil
}

// Check refuses an upload of a kind or size that is not taken.
func Check(name string, size int64) error {
	if size <= 0 || size > proto.MaxImageSize {
		return api.Errorf(proto.CodeTooLarge, "an image is at most %d MB", proto.MaxImageSize>>20)
	}
	if types[strings.ToLower(filepath.Ext(name))] == "" {
		return api.Errorf(proto.CodeInvalid, "attach a PNG, JPEG, GIF or WebP image")
	}
	return nil
}

// rel is path below checkout's uploads in the form Path makes, or false.
func rel(checkout, path string) (string, bool) {
	if path != filepath.Clean(path) {
		return "", false
	}
	r, err := filepath.Rel(Dir(checkout), path)
	if err != nil || !filepath.IsLocal(r) || !isUpload.MatchString(r) {
		return "", false
	}
	return r, true
}

func notPlain(name string) error {
	return api.Errorf(proto.CodeForbidden, "%s in this folder is a link or a file, not a folder Flockdeck can keep uploads in", name)
}

// openFolder opens checkout's uploads folder as a root of its own, first
// making it when create is set. Each step there must be a real folder.
func openFolder(checkout string, create bool) (*os.Root, error) {
	root, err := os.OpenRoot(checkout)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	dir := ""
	for _, part := range strings.Split(Folder, "/") {
		dir = filepath.Join(dir, part)
		fi, err := root.Lstat(dir)
		if errors.Is(err, fs.ErrNotExist) && create {
			if err := root.Mkdir(dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
				return nil, err
			}
			fi, err = root.Lstat(dir)
		}
		if err != nil {
			return nil, err
		}
		if fi.Mode().Type() != fs.ModeDir {
			return nil, notPlain(filepath.ToSlash(dir))
		}
	}
	return root.OpenRoot(dir)
}

// keepOutOfGit gives the uploads folder its .gitignore. One already there is
// left as it is when it says the same, and refused otherwise: one that is a
// link could lead the write elsewhere, and one of the repository's own may
// not keep the uploads out of git.
func keepOutOfGit(up *os.Root) error {
	f, err := up.OpenFile(".gitignore", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err == nil {
		_, err = f.WriteString(ignoreAll)
		return errors.Join(err, f.Close())
	}
	if !errors.Is(err, fs.ErrExist) {
		return err
	}
	fi, err := up.Lstat(".gitignore")
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return notPlain(Folder + "/.gitignore")
	}
	// Flockdeck's is ignoreAll and nothing more: one of another size is not
	// read at all, however large.
	var have []byte
	if fi.Size() == int64(len(ignoreAll)) {
		if have, err = up.ReadFile(".gitignore"); err != nil {
			return err
		}
	}
	if string(have) != ignoreAll {
		return api.Errorf(proto.CodeForbidden, "%s/.gitignore is not Flockdeck's, so it may not keep uploads out of git", Folder)
	}
	return nil
}

// Is says whether path is an upload of checkout: named as Path names one, and
// a file there, reached through real folders and with no other name.
func Is(checkout, path string) bool {
	r, ok := rel(checkout, path)
	if !ok {
		return false
	}
	f, err := openUpload(checkout, r)
	if err != nil {
		return false
	}
	return f.Close() == nil
}

// openUpload opens the upload at r below checkout's uploads. The file must be
// a plain file of one name: a hard link could name a file outside the
// checkout, and Carry would copy it into a helper's folder.
func openUpload(checkout, r string) (*os.File, error) {
	up, err := openFolder(checkout, false)
	if err != nil {
		return nil, err
	}
	defer up.Close()
	if fi, err := up.Lstat(filepath.Dir(r)); err != nil || fi.Mode().Type() != fs.ModeDir {
		return nil, errNotUpload
	}
	if fi, err := up.Lstat(r); err != nil || !fi.Mode().IsRegular() {
		return nil, errNotUpload
	}
	// Through the uploads folder's own root, so a link put in place since
	// leads nowhere outside it.
	f, err := up.Open(r)
	if err != nil {
		return nil, err
	}
	fi, err := f.Stat()
	if err == nil && (!fi.Mode().IsRegular() || fi.Size() > proto.MaxImageSize) {
		err = errNotUpload
	}
	if err == nil {
		var n uint64
		if n, err = files.Links(f); err == nil && n != 1 {
			err = errNotUpload
		}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// readUpload is the content of the upload at r below checkout's uploads.
func readUpload(checkout, r string) ([]byte, error) {
	f, err := openUpload(checkout, r)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, proto.MaxImageSize))
}

// Save writes data to path, which Path chose in checkout. The bytes must be
// the image the name says.
func Save(checkout, path string, data []byte) error {
	r, ok := rel(checkout, path)
	if !ok {
		return api.Errorf(proto.CodeInvalid, "that is not where an upload goes")
	}
	if http.DetectContentType(data) != types[strings.ToLower(filepath.Ext(path))] {
		return api.Errorf(proto.CodeInvalid, "that file is not the image its name says")
	}
	return write(checkout, r, data)
}

// write puts data in a new file at r below checkout's uploads. None of it may
// land in Flockdeck's state folder, which a checkout could hold.
func write(checkout, r string, data []byte) error {
	if files.Protected(Dir(checkout)) {
		return api.Errorf(proto.CodeForbidden, "uploads cannot go in Flockdeck's own state folder")
	}
	up, err := openFolder(checkout, true)
	if err != nil {
		return err
	}
	defer up.Close()
	if err := keepOutOfGit(up); err != nil {
		return err
	}
	dir := filepath.Dir(r)
	if err := up.Mkdir(dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	if fi, err := up.Lstat(dir); err != nil || fi.Mode().Type() != fs.ModeDir {
		return errors.Join(err, notPlain(Folder+"/"+filepath.ToSlash(dir)))
	}
	f, err := up.OpenFile(r, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	return errors.Join(err, f.Close())
}

// Carry copies the uploads of from that text and images name into to, when
// that is another checkout, and returns text and images naming the copies. A
// helper in a worktree of its own, or a session started in a new one, can
// then read what its task refers to inside its own folder. Only the names of
// what was copied change.
func Carry(from []string, to, text string, images []string) (string, []string, error) {
	images = slices.Clone(images)
	for _, src := range from {
		if src == "" || sameDir(src, to) {
			continue
		}
		c := carrier{src: src, to: to, find: finder(Dir(src)), moved: map[string]string{}}
		text = c.rewrite(text)
		for i := range images {
			images[i] = c.rewrite(images[i])
		}
		if c.failed != nil {
			return "", nil, c.failed
		}
	}
	return text, images, nil
}

// finder matches the path of an upload below dir, as a task may write it: with
// either separator on Windows, and in any case where names ignore it. Its one
// group is the part below dir.
func finder(dir string) *regexp.Regexp {
	parts := strings.Split(dir, string(filepath.Separator))
	for i, p := range parts {
		parts[i] = regexp.QuoteMeta(p)
	}
	flags := ""
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		flags = "(?i)"
	}
	return regexp.MustCompile(flags + strings.Join(parts, sep) + sep + `(` + uploadDir + sep + uploadFile + `)`)
}

// carrier copies the uploads of one checkout into another.
type carrier struct {
	src, to string
	find    *regexp.Regexp
	moved   map[string]string // an upload's path to its copy's
	failed  error
}

// rewrite names the copies of the uploads s names, and leaves the rest of s
// as it was written.
func (c *carrier) rewrite(s string) string {
	return c.find.ReplaceAllStringFunc(s, func(match string) string {
		below := c.find.FindStringSubmatch(match)[1]
		if dst, ok := c.carry(filepath.Join(Dir(c.src), filepath.FromSlash(below))); ok {
			return dst
		}
		return match
	})
}

// carry copies the upload at path, and says where the copy is. It is false
// for what is not an upload, and for a copy that failed, which c.failed then
// holds.
func (c *carrier) carry(path string) (string, bool) {
	if dst, ok := c.moved[path]; ok {
		return dst, true
	}
	r, ok := rel(c.src, path)
	if !ok {
		return "", false
	}
	data, err := readUpload(c.src, r)
	if err != nil {
		return "", false
	}
	err = write(c.to, r, data)
	if errors.Is(err, fs.ErrExist) {
		if have, readErr := readUpload(c.to, r); readErr == nil && bytes.Equal(have, data) {
			err = nil
		}
	}
	if err != nil {
		c.failed = errors.Join(c.failed, err)
		return "", false
	}
	dst := filepath.Join(Dir(c.to), r)
	c.moved[path] = dst
	return dst, true
}

func sameDir(a, b string) bool {
	x, errA := os.Stat(a)
	y, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(x, y)
}

// Tracked lists the files git tracks under path in dir, relative to dir and
// with forward slashes. A folder that is not in a repository tracks nothing.
type Tracked func(ctx context.Context, dir, path string) ([]string, error)

// Sweep deletes the uploads in checkout last changed more than KeepFor before
// now. A folder the repository tracks is not Flockdeck's and stays. Claude
// keeps an image in its transcript once it has read it, so a resumed
// conversation does not need the file.
//
// A clock set a month forward made every upload a month old at once, an
// image in a prompt still queued too. So one goes only once an earlier sweep,
// expiry.Confirm before, found it as old (see package expiry). What each sweep
// found is kept in seenFile, outside the checkout.
func Sweep(ctx context.Context, checkout string, now time.Time, tracked Tracked, seenFile string) error {
	up, err := openFolder(checkout, false)
	if err != nil {
		return nil // no uploads, or no folder of Flockdeck's to hold them
	}
	defer up.Close()
	old := expired(up, now)
	if len(old) > 0 {
		list, err := tracked(ctx, checkout, Folder)
		if err != nil {
			return err
		}
		for _, f := range list {
			below, ok := strings.CutPrefix(f, Folder+"/")
			if !ok {
				continue
			}
			dir, _, _ := strings.Cut(below, "/")
			old = slices.DeleteFunc(old, func(name string) bool { return strings.EqualFold(name, dir) })
		}
	}
	return removeDue(up, old, now, seenFile)
}

// removeDue deletes those of old that an earlier sweep, expiry.Confirm
// before, found as old too, and keeps what this one found in seenFile.
func removeDue(up *os.Root, old []string, now time.Time, seenFile string) error {
	seen := expiry.At(expiry.Load(seenFile), now)
	old = slices.DeleteFunc(old, func(name string) bool { return !seen.Due(name) })
	err := removeAll(up, old)
	found := seen.Found(old...)
	if len(found) > 0 {
		err = errors.Join(err, os.MkdirAll(filepath.Dir(seenFile), 0o700))
	}
	return errors.Join(err, expiry.Save(seenFile, found))
}

// SweepFolder deletes the uploads in dir, a folder of uploads outside any
// checkout, last changed more than KeepFor before now and found so a sweep
// expiry.Confirm before too (see Sweep), and then dir itself if that left it
// empty.
func SweepFolder(dir string, now time.Time, seenFile string) error {
	up, err := os.OpenRoot(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	err = removeDue(up, expired(up, now), now, seenFile)
	up.Close()
	if left, readErr := os.ReadDir(dir); readErr == nil && len(left) == 0 {
		err = errors.Join(err, os.Remove(dir))
	}
	return err
}

// expired is the upload folders in up last changed more than KeepFor before
// now.
func expired(up *os.Root, now time.Time) []string {
	list, err := fs.ReadDir(up.FS(), ".")
	if err != nil {
		return nil
	}
	var old []string
	for _, e := range list {
		if e.Type() == fs.ModeDir && isUploadDir.MatchString(e.Name()) && now.Sub(lastChange(up, e.Name())) > KeepFor {
			old = append(old, e.Name())
		}
	}
	return old
}

func removeAll(up *os.Root, names []string) error {
	var failed error
	for _, name := range names {
		failed = errors.Join(failed, up.RemoveAll(name))
	}
	return failed
}

// lastChange is the newest time of a folder and the files in it.
func lastChange(root *os.Root, dir string) time.Time {
	var t time.Time
	if fi, err := root.Lstat(dir); err == nil {
		t = fi.ModTime()
	}
	list, _ := fs.ReadDir(root.FS(), filepath.ToSlash(dir))
	for _, f := range list {
		if fi, err := f.Info(); err == nil && fi.ModTime().After(t) {
			t = fi.ModTime()
		}
	}
	return t
}
