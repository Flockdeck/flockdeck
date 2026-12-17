//go:build !windows

package files

import "os"

// diskHandle says whether f is a file or folder, and not a device or a FIFO.
func diskHandle(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && (fi.Mode().IsRegular() || fi.IsDir())
}
