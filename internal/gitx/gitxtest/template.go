package gitxtest

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// Template is a folder of repositories made once per test binary and copied
// for each test that wants them. Making a repository takes several git
// processes, which cost far more than copying its files, most of all on
// Windows.
type Template struct {
	build func(t testing.TB, root string)
	once  sync.Once
	root  string
	ready bool
}

// NewTemplate returns a template that build fills on first use. A path build
// writes into a repository's configuration (a remote's URL) has to be in the
// form filepath.ToSlash gives, so Copy can point it at the copy.
func NewTemplate(build func(t testing.TB, root string)) *Template {
	return &Template{build: build}
}

// Copy copies the template's folder into a new temporary folder of t and
// returns it. A file named config that names the template's folder is
// rewritten to name the copy's, so a remote in the copy is the copy beside it.
// File times are kept, so the index's record of the files stays current.
func (tp *Template) Copy(t testing.TB) string {
	t.Helper()
	tp.once.Do(func() {
		root, err := os.MkdirTemp("", "gitxtest-template-")
		if err != nil {
			t.Fatal(err)
		}
		tp.root = root
		tp.build(t, root)
		tp.ready = true
	})
	if !tp.ready {
		t.Fatal("making the template repositories failed in an earlier test")
	}
	dst := t.TempDir()
	from, to := filepath.ToSlash(tp.root), filepath.ToSlash(dst)
	err := filepath.WalkDir(tp.root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(tp.root, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		if d.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if d.Name() == "config" {
			b = []byte(strings.ReplaceAll(string(b), from, to))
		}
		if err := os.WriteFile(target, b, info.Mode().Perm()); err != nil {
			return err
		}
		return os.Chtimes(target, info.ModTime(), info.ModTime())
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

// Remove deletes the template's folder. TestMain calls it once the tests have
// run.
func (tp *Template) Remove() {
	if tp.root != "" {
		os.RemoveAll(tp.root)
	}
}
