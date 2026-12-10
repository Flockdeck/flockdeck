package main

// The site's #ide section links the release's files on GitHub by their full,
// versioned names, and shows each file's SHA-256 from its signed checksums.txt.

// ideFile is one file of an IDE release the page offers.
type ideFile struct {
	// Suffix is the file's name after "flockdeck_<version>_", as
	// ide/build/pack and the release workflow name it.
	Suffix string
	Label  string
	// Name and Sum are filled in by parseRelease: the file's full name and its
	// SHA-256.
	Name, Sum string
}

// ideSystem is the files offered for one operating system, and what to know
// before opening them.
type ideSystem struct {
	ID, Name string
	Files    []ideFile
}

// ideSystems are the files the #ide section offers, by system. The macOS
// tar.gz files are what the updater takes; the zip files are the ones made to
// download by hand (see ide/build/pack), so the page offers those.
var ideSystems = []ideSystem{
	{ID: "windows", Name: "Windows", Files: []ideFile{
		{Suffix: "windows-installer.exe", Label: "Installer (x64 and Arm)"},
		{Suffix: "windows_amd64.zip", Label: "Zip (x64)"},
		{Suffix: "windows_arm64.zip", Label: "Zip (Arm)"},
	}},
	{ID: "macos", Name: "macOS", Files: []ideFile{
		{Suffix: "darwin_arm64.zip", Label: "Apple silicon"},
		{Suffix: "darwin_amd64.zip", Label: "Intel"},
	}},
	{ID: "linux", Name: "Linux", Files: []ideFile{
		{Suffix: "linux_amd64.deb", Label: ".deb (x64)"},
		{Suffix: "linux_arm64.deb", Label: ".deb (Arm)"},
		{Suffix: "linux_amd64.rpm", Label: ".rpm (x64)"},
		{Suffix: "linux_arm64.rpm", Label: ".rpm (Arm)"},
		{Suffix: "linux_amd64.tar.gz", Label: ".tar.gz (x64)"},
		{Suffix: "linux_arm64.tar.gz", Label: ".tar.gz (Arm)"},
	}},
}
