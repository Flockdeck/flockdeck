package files

import (
	"os"

	"golang.org/x/sys/windows"
)

// diskHandle says whether f is a file or folder on a disk, and not a device
// such as NUL or the console.
func diskHandle(f *os.File) bool {
	t, err := windows.GetFileType(windows.Handle(f.Fd()))
	return err == nil && t == windows.FILE_TYPE_DISK
}
