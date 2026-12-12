package files

import (
	"path/filepath"
	"syscall"
)

// diskName is the name the entry name of the folder dir has on disk, which
// Windows finds whatever case name is in.
func diskName(dir, name string) (string, error) {
	p, err := syscall.UTF16PtrFromString(filepath.Join(dir, name))
	if err != nil {
		return "", err
	}
	var d syscall.Win32finddata
	h, err := syscall.FindFirstFile(p, &d)
	if err != nil {
		return "", err
	}
	syscall.FindClose(h)
	return syscall.UTF16ToString(d.FileName[:]), nil
}
