//go:build !windows

package files

import (
	"errors"
	"os"
	"syscall"
)

// Links is how many names the open file f has. A hard link is a second name:
// a plain file that may be one kept anywhere else on the same volume.
func Links(f *os.File) (uint64, error) {
	fi, err := f.Stat()
	if err != nil {
		return 0, err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, errors.New("no link count")
	}
	return uint64(st.Nlink), nil
}
