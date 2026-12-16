package state

import (
	"os"

	"github.com/jmwri/flockdeck/ide/internal/diskfree"
	"github.com/jmwri/flockdeck/ide/internal/statefile"
	"github.com/jmwri/flockdeck/internal/store"
)

// Folder is the state directory as the doctor looks at it.
type Folder struct{ Dir string }

func (f Folder) Path() string { return f.Dir }

// Writable makes a file in the directory and removes it.
func (f Folder) Writable() error {
	tmp, err := os.CreateTemp(f.Dir, ".writable-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	err = tmp.Close()
	if rmErr := os.Remove(name); err == nil {
		err = rmErr
	}
	return err
}

// Private reports whether only the owner may open the directory: on Windows,
// the owner with the system and the administrators a profile lets in.
func (f Folder) Private() (bool, error) { return store.Private(f.Dir) }

// Free is the space this user may still use on the directory's drive.
func (f Folder) Free() (uint64, error) { return diskfree.Free(f.Dir) }

// SetAside is the state files that could not be read and were moved aside.
func (f Folder) SetAside() ([]string, error) { return statefile.Damaged(f.Dir) }
