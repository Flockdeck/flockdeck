package selfupdate

import "fmt"

// Platform is an operating system and architecture a release is built for.
type Platform struct{ OS, Arch string }

// Platforms are the platforms every release has an archive for. cmd/release
// signs no release that lacks one.
var Platforms = []Platform{
	{"windows", "amd64"},
	{"windows", "arm64"},
	{"linux", "amd64"},
	{"linux", "arm64"},
	{"darwin", "amd64"},
	{"darwin", "arm64"},
}

// ArchiveName is the archive a release of version holds for goos and goarch:
// flockdeck_<version>_<os>_<arch>, a .zip for Windows and a .tar.gz for the
// rest. cmd/release publishes under it, the install scripts download it, and
// an installed copy updates from it.
func ArchiveName(version, goos, goarch string) string {
	return "flockdeck_" + version + archiveSuffix(goos, goarch)
}

// archiveSuffix is what ArchiveName puts after the version.
func archiveSuffix(goos, goarch string) string {
	ext := ".tar.gz"
	if goos == "windows" {
		ext = ".zip"
	}
	return fmt.Sprintf("_%s_%s%s", goos, goarch, ext)
}
