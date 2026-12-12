package files

import (
	"os"
	"syscall"
)

// Links is how many names the open file f has. A hard link is a second name:
// a plain file that may be one kept anywhere else on the same volume.
func Links(f *os.File) (uint64, error) {
	var d syscall.ByHandleFileInformation
	if err := syscall.GetFileInformationByHandle(syscall.Handle(f.Fd()), &d); err != nil {
		return 0, err
	}
	return uint64(d.NumberOfLinks), nil
}
