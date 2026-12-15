package state

import (
	"os"
	"runtime"

	"github.com/jmwri/flockdeck/ide/internal/diskfree"
	"github.com/jmwri/flockdeck/ide/internal/statefile"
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

// Private reports whether only the owner may open the directory. Windows has
// no such bits: the directory is in the user's own profile.
func (f Folder) Private() (bool, error) {
	if runtime.GOOS == "windows" {
		return true, nil
	}
	fi, err := os.Stat(f.Dir)
	if err != nil {
		return false, err
	}
	return fi.Mode().Perm()&0o077 == 0, nil
}

// Free is the space this user may still use on the directory's drive.
func (f Folder) Free() (uint64, error) { return diskfree.Free(f.Dir) }

// SetAside is the state files that could not be read and were moved aside.
func (f Folder) SetAside() ([]string, error) { return statefile.Damaged(f.Dir) }
