//go:build !windows && !linux && !darwin && !freebsd

package state

import (
	"errors"
	"runtime"
)

func freeSpace(string) (uint64, error) {
	return 0, errors.New("free space is not read on " + runtime.GOOS)
}
