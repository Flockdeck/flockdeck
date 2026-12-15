package files

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// macOS stores a name as it was made, and its apps often make one with its
// accents as separate characters (NFD), while git there reports every name
// with them composed (NFC). A name listed as stored would not match the same
// file in git status, so where names are composed, the names the host lists
// are composed as git's are, and a composed name a client sends is found on
// disk in whichever form it is stored.

// precompose says whether names are listed composed: on macOS, as git does.
// A variable so that a test can turn it on anywhere.
var precompose = runtime.GOOS == "darwin"

// composed is name with its characters composed (NFC).
func composed(name string) string { return norm.NFC.String(name) }

// shown is the name, or slash-separated path, that a name stored on disk is
// listed by.
func shown(name string) string {
	if !precompose {
		return name
	}
	return composed(name)
}

// storedIn is the name of the entry of folder, in root, that name is shown
// as, when no entry is stored under name itself: name when there is none.
func storedIn(root *os.Root, folder, name string) string {
	if !precompose || !nonASCII(name) {
		return name
	}
	f, err := root.Open(folder)
	if err != nil {
		return name
	}
	defer f.Close()
	entries, err := f.ReadDir(-1)
	if err != nil {
		return name
	}
	want := composed(name)
	for _, e := range entries {
		if e.Name() != name && composed(e.Name()) == want {
			return e.Name()
		}
	}
	return name
}

// nonASCII says whether name holds anything outside ASCII, and so may be
// stored in another form.
func nonASCII(name string) bool {
	return strings.ContainsFunc(name, func(r rune) bool { return r >= 0x80 })
}

// lstatStored is root.Lstat of next, the entry name in folder done, or, when
// nothing is there by that name, of the entry it is shown as: with the path
// that was found.
func lstatStored(root *os.Root, done, name string) (string, fs.FileInfo, error) {
	next := filepath.Join(done, name)
	fi, err := root.Lstat(next)
	if !errors.Is(err, fs.ErrNotExist) {
		return next, fi, err
	}
	if stored := storedIn(root, done, name); stored != name {
		at := filepath.Join(done, stored)
		if fi, err := root.Lstat(at); err == nil {
			return at, fi, nil
		}
	}
	return next, fi, err
}
