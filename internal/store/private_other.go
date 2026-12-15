//go:build !windows

package store

import "os"

// Private reports whether only the owner may open dir.
func Private(dir string) (bool, error) {
	fi, err := os.Stat(dir)
	if err != nil {
		return false, err
	}
	return fi.Mode().Perm()&0o077 == 0, nil
}

// narrow lets the owner alone open dir.
func narrow(dir string) error { return os.Chmod(dir, 0o700) }
