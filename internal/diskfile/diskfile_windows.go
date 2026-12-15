package diskfile

import (
	"io/fs"
	"syscall"
)

func attributes(fi fs.FileInfo) (uint32, bool) {
	d, ok := fi.Sys().(*syscall.Win32FileAttributeData)
	if !ok || d == nil {
		return 0, false
	}
	return d.FileAttributes, true
}

// cloudFile reads path's reparse tag, which fs.FileInfo does not carry, from
// its directory entry: no handle is opened, so nothing is downloaded.
func cloudFile(fi fs.FileInfo, path string) bool {
	a, ok := attributes(fi)
	if !ok || a&attrReparsePoint == 0 {
		return false
	}
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return false
	}
	var d syscall.Win32finddata
	h, err := syscall.FindFirstFile(p, &d)
	if err != nil {
		return false
	}
	syscall.FindClose(h)
	return classify(d.FileAttributes, d.Reserved0).cloud
}
