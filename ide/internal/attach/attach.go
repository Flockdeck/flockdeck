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
package attach

import (
	"bytes"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/internal/id"
	"github.com/jmwri/flockdeck/ide/proto"
)

// Folder is where a checkout's uploads are, relative to it.
const Folder = ".flockdeck/attachments"

// KeepFor is how long an upload is kept.
const KeepFor = 30 * 24 * time.Hour

var types = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp",
}

// An upload is a folder of 16 hex digits below Folder, so a client's name can
// neither escape nor overwrite, and the image in it.
const (
	uploadDir  = `[0-9a-f]{16}`
	uploadName = uploadDir + `[\\/]image-[A-Za-z0-9_-]{0,40}\.(?:png|jpe?g|gif|webp)`
)

var (
	isUploadDir = regexp.MustCompile(`^` + uploadDir + `$`)
	isUpload    = regexp.MustCompile(`^` + uploadName + `$`)
)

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

// Is says whether path is an upload of checkout: named as Path names one, and
// a file there, reached without leaving the checkout.
func Is(checkout, path string) bool {
	r, ok := rel(checkout, path)
	if !ok {
		return false
	}
	root, err := os.OpenRoot(checkout)
	if err != nil {
		return false
	}
	defer root.Close()
	fi, err := root.Lstat(filepath.Join(filepath.FromSlash(Folder), r))
	return err == nil && fi.Mode().IsRegular()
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

// write puts data at r below checkout's uploads. Every step stays in the
// checkout, and none may land in Flockdeck's state folder, which a link in
// the checkout could lead to.
func write(checkout, r string, data []byte) error {
	if files.Protected(Dir(checkout)) {
		return api.Errorf(proto.CodeForbidden, "uploads cannot go in Flockdeck's own state folder")
	}
	root, err := os.OpenRoot(checkout)
	if err != nil {
		return err
	}
	defer root.Close()
	dir := filepath.FromSlash(Folder)
	if err := root.MkdirAll(filepath.Join(dir, filepath.Dir(r)), 0o700); err != nil {
		return err
	}
	if err := root.WriteFile(filepath.Join(dir, ".gitignore"), []byte("*\n"), 0o600); err != nil {
		return err
	}
	f, err := root.OpenFile(filepath.Join(dir, r), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	return errors.Join(err, f.Close())
}

// Carry copies the uploads of from that text and images name into to, when
// that is another checkout, and returns text and images naming the copies. A
// helper in a worktree of its own, or a session started in a new one, can
// then read what its task refers to inside its own folder. Names of anything
// else are left as they are.
func Carry(from []string, to, text string, images []string) (string, []string, error) {
	images = append([]string(nil), images...)
	for _, src := range from {
		if src == "" || sameDir(src, to) {
			continue
		}
		prefix := Dir(src) + string(filepath.Separator)
		find := regexp.MustCompile(`(?i)` + regexp.QuoteMeta(prefix) + uploadName)
		var failed error
		moved := map[string]string{}
		carry := func(path string) string {
			if dst, ok := moved[path]; ok {
				return dst
			}
			r, ok := rel(src, path)
			if !ok || !Is(src, path) {
				return path
			}
			data, err := os.ReadFile(path)
			if err == nil {
				err = write(to, r, data)
				if errors.Is(err, fs.ErrExist) && sameFile(Dir(to), r, data) {
					err = nil
				}
			}
			if err != nil {
				failed = errors.Join(failed, err)
				return path
			}
			dst := filepath.Join(Dir(to), r)
			moved[path] = dst
			return dst
		}
		text = find.ReplaceAllStringFunc(text, func(path string) string {
			// Named as the prefix is, which on Windows may differ in case.
			return carry(prefix + path[len(prefix):])
		})
		for i, image := range images {
			if strings.HasPrefix(image, prefix) {
				images[i] = carry(image)
			}
		}
		if failed != nil {
			return "", nil, failed
		}
	}
	return text, images, nil
}

func sameDir(a, b string) bool {
	x, errA := os.Stat(a)
	y, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(x, y)
}

func sameFile(dir, r string, data []byte) bool {
	have, err := os.ReadFile(filepath.Join(dir, r))
	return err == nil && bytes.Equal(have, data)
}

// Sweep deletes the uploads in checkout last changed more than KeepFor before
// now. Claude keeps an image in its transcript once it has read it, so a
// resumed conversation does not need the file.
func Sweep(checkout string, now time.Time) error {
	root, err := os.OpenRoot(checkout)
	if err != nil {
		return nil
	}
	defer root.Close()
	dir := filepath.FromSlash(Folder)
	list, err := fs.ReadDir(root.FS(), Folder)
	if err != nil {
		return nil
	}
	var failed error
	for _, e := range list {
		if !e.IsDir() || !isUploadDir.MatchString(e.Name()) {
			continue
		}
		name := filepath.Join(dir, e.Name())
		if now.Sub(lastChange(root, name)) > KeepFor {
			failed = errors.Join(failed, root.RemoveAll(name))
		}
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
