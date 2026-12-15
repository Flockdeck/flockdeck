//go:build !windows

package files

// folderAccessBlocks is Windows' controlled folder access, which no other
// system has.
func folderAccessBlocks() bool { return false }
