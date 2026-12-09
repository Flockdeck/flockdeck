// Command winres writes the Windows resources of flockdeck.exe and
// flockdeck-app.exe: the icon Explorer, the taskbar and Task Manager show, and
// the version on the file's Details tab. They go beside each program's source
// as rsrc_windows_<arch>.syso, which go build links in on Windows only. The
// files are made for each build and not committed, because they carry the
// version; a plain go build without them gives a program with no icon.
//
//	go run ./ide/build/winres -version v1.0.0 -arch amd64
//
// Run it from the repository root. It runs go-winres at a fixed version
// through go run, so nothing is installed. The resource files are in
// ide/build/windows/winres. There is deliberately no manifest in them: one that
// declares DPI awareness would change how the window is sized.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
)

// goWinres is the tool, pinned.
const goWinres = "github.com/tc-hib/go-winres@v0.3.3"

// programs are the Windows programs, by the name of their resource file and
// the directory of their main package.
var programs = []struct{ name, dir string }{
	{"flockdeck", "ide/cmd/flockdeck"},
	{"flockdeck-app", "ide/cmd/flockdeck-app"},
}

var semver = regexp.MustCompile(`^(?:ide-)?v(\d+)\.(\d+)\.(\d+)(?:[-+].*)?$`)

// windowsVersion is a release tag as the four numbers a Windows version is:
// v1.2.3-rc.1 and ide-v1.2.3 are 1.2.3.0. Anything that is not a tag, such as dev or a
// commit, is 0.0.0.0, and so is a tag with a number Windows cannot hold.
func windowsVersion(tag string) string {
	m := semver.FindStringSubmatch(tag)
	if m == nil {
		return "0.0.0.0"
	}
	for _, n := range m[1:] {
		if v, err := strconv.Atoi(n); err != nil || v > 0xffff {
			return "0.0.0.0"
		}
	}
	return m[1] + "." + m[2] + "." + m[3] + ".0"
}

func main() {
	version := flag.String("version", "dev", "the release's tag, such as v1.0.0")
	arch := flag.String("arch", "amd64", "amd64, arm64, or both separated by a comma")
	flag.Parse()
	v := windowsVersion(*version)
	for _, p := range programs {
		cmd := exec.Command("go", "run", goWinres, "make",
			"--in", filepath.Join("ide", "build", "windows", "winres", p.name+".json"),
			"--out", filepath.Join(p.dir, "rsrc"),
			"--arch", *arch,
			"--file-version", v, "--product-version", v)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "winres: %s: %v\n", p.name, err)
			os.Exit(1)
		}
	}
}
