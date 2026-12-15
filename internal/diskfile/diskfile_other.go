//go:build !windows

package diskfile

import "io/fs"

func attributes(fs.FileInfo) (uint32, bool) { return 0, false }

func cloudFile(fs.FileInfo, string) bool { return false }
