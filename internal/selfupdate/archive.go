package selfupdate

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// notInArchive is unpack's error for a file the archive does not hold.
type notInArchive struct{ name string }

func (e notInArchive) Error() string { return "archive does not contain " + e.name }

// unpack writes one program, name, out of the archive to dest.
func unpack(archive, dest, name string) error {
	if strings.HasSuffix(archive, ".zip") {
		return unzip(archive, dest, name)
	}
	return untar(archive, dest, name)
}

func unzip(archive, dest, name string) error {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer zr.Close()

	for _, f := range zr.File {
		if filepath.Base(f.Name) != name {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		defer rc.Close()
		return writeBinary(dest, rc)
	}
	return notInArchive{name}
}

func untar(archive, dest, name string) error {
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
			break
		}
		if err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg || filepath.Base(h.Name) != name {
			continue
		}
		return writeBinary(dest, tr)
	}
	return notInArchive{name}
}

func writeBinary(dest string, r io.Reader) error {
	f, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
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
	return os.Chmod(dest, 0o755)
}
