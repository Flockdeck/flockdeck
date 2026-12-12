package gitx

import (
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// onAnotherMachine reports whether path is a network path: a UNC path, in
// any of its spellings, or one on a drive mapped to a share.
func onAnotherMachine(path string) bool {
	if rest, ok := strings.CutPrefix(path, `\\?\`); ok {
		if len(rest) >= 4 && strings.EqualFold(rest[:4], `UNC\`) {
			return true
		}
		path = rest
	}
	vol := filepath.VolumeName(path)
	if len(vol) != 2 || vol[1] != ':' {
		// \\server\share, or //server/share: windows reads both.
		return len(vol) > 2
	}
	root, err := windows.UTF16PtrFromString(vol + `\`)
	if err != nil {
		return true
	}
	return windows.GetDriveType(root) == windows.DRIVE_REMOTE
}
