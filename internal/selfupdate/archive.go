package selfupdate

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// notInArchive is unpack's error for a file the archive does not hold.
type notInArchive struct{ name string }

func (e notInArchive) Error() string { return "archive does not contain " + e.name }

// member is one file or directory in an archive.
type member struct {
	name string // as the archive gives it, with forward slashes
	dir  bool
	mode fs.FileMode
}

// errDone ends eachMember early, with nothing wrong.
var errDone = errors.New("done")

// eachMember calls fn with each file and directory in the archive, a file's
// bytes in r, until fn returns an error. Links and other kinds are skipped.
func eachMember(archive string, fn func(m member, r io.Reader) error) error {
	if strings.HasSuffix(archive, ".zip") {
		return eachZipMember(archive, fn)
	}
	return eachTarMember(archive, fn)
}

func eachZipMember(archive string, fn func(m member, r io.Reader) error) error {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer zr.Close()
	for _, f := range zr.File {
		info := f.FileInfo()
		if !info.IsDir() && !info.Mode().IsRegular() {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		err = fn(member{name: f.Name, dir: info.IsDir(), mode: info.Mode().Perm()}, rc)
		rc.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func eachTarMember(archive string, fn func(m member, r io.Reader) error) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeDir {
			continue
		}
		m := member{name: h.Name, dir: h.Typeflag == tar.TypeDir, mode: fs.FileMode(h.Mode).Perm()}
		if err := fn(m, tr); err != nil {
			return err
		}
	}
}

// unpack writes one program, name, out of the archive to dest. It is found
// by its name wherever it sits in the archive.
func unpack(archive, dest, name string) error {
	err := eachMember(archive, func(m member, r io.Reader) error {
		if m.dir || path.Base(m.name) != name {
			return nil
		}
		if err := writeFile(dest, r, 0o755); err != nil {
			return err
		}
		return errDone
	})
	if errors.Is(err, errDone) {
		return nil
	}
	if err != nil {
		return err
	}
	return notInArchive{name}
}

// inContents is where the archive's member name sits inside the Contents
// folder of an app bundle (X.app/Contents/...), "" for that folder itself,
// and which bundle that is. ok is false for anything outside one, and for a
// path that would climb out of it.
func inContents(name string) (rel, bundle string, ok bool) {
	parts := strings.SplitN(strings.TrimSuffix(name, "/"), "/", 3)
	if len(parts) < 2 || !strings.HasSuffix(parts[0], ".app") || parts[1] != "Contents" {
		return "", "", false
	}
	if len(parts) == 2 {
		return "", parts[0], true
	}
	if !filepath.IsLocal(parts[2]) {
		return "", "", false
	}
	return parts[2], parts[0], true
}

// unpackContents writes the Contents folder of the app bundle the archive
// holds, a macOS release's Flockdeck.app, to dest, keeping each file's mode.
// It is notInArchive when the archive holds no bundle. Only the first bundle
// is taken.
func unpackContents(archive, dest string) error {
	first := ""
	err := eachMember(archive, func(m member, r io.Reader) error {
		rel, bundle, ok := inContents(m.name)
		if !ok || first != "" && bundle != first {
			return nil
		}
		first = bundle
		target := filepath.Join(dest, filepath.FromSlash(rel))
		if m.dir {
			return os.MkdirAll(target, 0o755)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		mode := m.mode
		if mode == 0 {
			mode = 0o644
		}
		return writeFile(target, r, mode)
	})
	if err != nil {
		return err
	}
	if first == "" {
		return notInArchive{"an app bundle"}
	}
	return nil
}

// writeFile writes r to dest with the given mode.
func writeFile(dest string, r io.Reader, mode fs.FileMode) error {
	f, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, r)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(dest)
		return err
	}
	// The mode given to OpenFile is only a request, and an existing file keeps
	// the mode it had. On the platforms where it matters an unexecutable binary
	// would fail at the worst possible moment, after the swap.
	return os.Chmod(dest, mode)
}
