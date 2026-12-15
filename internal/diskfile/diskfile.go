// Package diskfile says what a file is beyond what fs.FileMode tells: on
// Windows a cloud provider's file (OneDrive and the like) is a reparse point,
// which Go reports as irregular, and one whose contents are online only is
// downloaded by the first read.
package diskfile

import "io/fs"

// Regular reports whether fi, read by Lstat or Stat of path, is a plain file:
// one Go calls regular, or on Windows a cloud provider's file, which reads and
// writes as one. path is absolute, or relative to the working directory.
func Regular(fi fs.FileInfo, path string) bool {
	if fi.Mode().IsRegular() {
		return true
	}
	return fi.Mode().Type() == fs.ModeIrregular && cloudFile(fi, path)
}

// OnlineOnly reports whether reading fi would first download its contents: a
// cloud provider's file that is not kept on this computer. Reads that sweep a
// whole folder, such as a search, leave such files out.
func OnlineOnly(fi fs.FileInfo) bool {
	a, ok := attributes(fi)
	return ok && classify(a, 0).onlineOnly
}

// The attributes and reparse tags that matter here, as Windows numbers them.
const (
	attrOffline            = 0x00001000
	attrReparsePoint       = 0x00000400
	attrRecallOnOpen       = 0x00040000
	attrRecallOnDataAccess = 0x00400000

	// tagCloud is IO_REPARSE_TAG_CLOUD; IO_REPARSE_TAG_CLOUD_1 to _F set
	// bits 12 to 15 as well.
	tagCloud     = 0x9000001A
	tagCloudMask = 0xFFFF0FFF
)

// kind is what a file's attributes and reparse tag say about it.
type kind struct {
	cloud      bool // a cloud provider's file
	onlineOnly bool // its contents are fetched when it is read
}

func classify(attrs, tag uint32) kind {
	return kind{
		cloud:      attrs&attrReparsePoint != 0 && tag&tagCloudMask == tagCloud,
		onlineOnly: attrs&(attrRecallOnDataAccess|attrRecallOnOpen|attrOffline) != 0,
	}
}
