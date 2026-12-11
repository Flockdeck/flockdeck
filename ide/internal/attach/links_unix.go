//go:build !windows

package attach

import (
	"errors"
	"os"
	"syscall"
)

// links is how many names the open file has.
func links(f *os.File) (uint64, error) {
	fi, err := f.Stat()
	if err != nil {
		return 0, err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, errors.New("attach: no link count")
	}
	return uint64(st.Nlink), nil
}
