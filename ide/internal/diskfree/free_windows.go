// Package diskfree reads how much disk space is free for a folder.
package diskfree

import "golang.org/x/sys/windows"

// Free is the bytes free to this user on the disk that holds dir.
func Free(dir string) (uint64, error) {
	path, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, err
	}
	var free uint64
	if err := windows.GetDiskFreeSpaceEx(path, &free, nil, nil); err != nil {
		return 0, err
	}
	return free, nil
}
