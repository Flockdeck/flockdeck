// Command pack builds one platform's programs and writes the release archives
// under the names the updater looks for. It builds nothing for another system
// where cgo is needed: run it on each system's own runner.
//
//	go run ./ide/build/pack -version v1.0.0 -os windows -arch amd64 -out dist
//
// The client must be built first (make web).
package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// tag is a release's tag, such as v1.2.3.
var tag = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$`)

type target struct {
	version, os, arch, out string
	app                    bool
}

func main() {
	var t target
	flag.StringVar(&t.version, "version", "", "the release's tag, such as v1.0.0")
	flag.StringVar(&t.os, "os", "", "windows, linux or darwin")
	flag.StringVar(&t.arch, "arch", "", "amd64 or arm64")
	flag.StringVar(&t.out, "out", "dist", "where the archives go")
	flag.BoolVar(&t.app, "app", true, "include the desktop window")
	flag.Parse()
	if err := run(t); err != nil {
		fmt.Fprintln(os.Stderr, "pack:", err)
		os.Exit(1)
	}
}

func (t target) exe(name string) string {
	if t.os == "windows" {
		return name + ".exe"
	}
	return name
}

// name is a file of this release for this platform. The updater requires the
// version in it.
func (t target) name(ext string) string {
	return fmt.Sprintf("flockdeck_%s_%s_%s%s", t.version, t.os, t.arch, ext)
}

// archives are the kinds written. The updater takes the zip on Windows and the
// tar.gz elsewhere; macOS has a zip too, to download by hand.
func (t target) archives() []string {
	switch t.os {
	case "windows":
		return []string{".zip"}
	case "darwin":
		return []string{".tar.gz", ".zip"}
	}
	return []string{".tar.gz"}
}

func run(t target) error {
	if !tag.MatchString(t.version) {
		return fmt.Errorf("-version is a tag such as v1.0.0 or v1.0.0-rc.1, not %q", t.version)
	}
	if t.os != "windows" && t.os != "linux" && t.os != "darwin" || t.arch != "amd64" && t.arch != "arm64" {
		return errors.New("-os is windows, linux or darwin and -arch amd64 or arm64")
	}
	if _, err := os.Stat("ide/internal/webui/dist/index.html"); err != nil {
		return errors.New("the client is not built: run make web from the repository root")
	}
	// Left in place, one directory a platform, for the installer and packages.
	bin := filepath.Join(t.out, "bin", t.os+"_"+t.arch)
	if err := os.MkdirAll(bin, 0o755); err != nil {
		return err
	}
	abs, err := filepath.Abs(bin)
	if err != nil {
		return err
	}
	if t.os == "windows" {
		// The icon and version in each .exe (ide/build/winres).
		if err := winres(t); err != nil {
			return err
		}
		defer removeWinres()
	}
	ld := "-s -w -X main.version=" + t.version
	host := filepath.Join(abs, t.exe("flockdeck"))
	if err := build(t, ".", "./ide/cmd/flockdeck", host, ld, false, ""); err != nil {
		return err
	}
	// Without tags: the one a test's build of the host has (see hostwait), or
	// any that GOFLAGS adds, fails the release.
	if err := checkTags(host, ""); err != nil {
		return err
	}
	app := ""
	if t.app {
		app = filepath.Join(abs, t.exe("flockdeck-app"))
		appLD := ld
		if t.os == "windows" {
			appLD += " -H=windowsgui"
		}
		// The production tag leaves the webview's developer tools, its own
		// context menu and Wails' dev server address out of a release.
		if err := build(t, "ide/cmd/flockdeck-app", ".", app, appLD, t.os != "windows", releaseTags); err != nil {
			return err
		}
		if err := checkTags(app, releaseTags); err != nil {
			return err
		}
	}
	extras := []string{"LICENSE", "THIRD-PARTY-NOTICES.md"}
	// What a headless install needs beside the program.
	switch t.os {
	case "linux":
		extras = append(extras, "ide/deploy/install.sh", "ide/build/linux/flockdeck.service")
	case "darwin":
		extras = append(extras, "ide/build/darwin/ai.flockdeck.host.plist")
	}
	var icon []byte
	if t.os == "darwin" && app != "" {
		src, err := os.ReadFile("ide/build/appicon.png")
		if err != nil {
			return err
		}
		if icon, err = icns(src); err != nil {
			return err
		}
	}
	files, err := programs(t, abs, host, app, icon, adhocSign)
	if err != nil {
		return err
	}
	for _, x := range extras {
		files = append(files, file(x))
	}
	for _, ext := range t.archives() {
		path := filepath.Join(t.out, t.name(ext))
		write := writeTarGz
		if ext == ".zip" {
			write = writeZip
		}
		if err := write(path, files); err != nil {
			return err
		}
		fmt.Println(path)
	}
	return nil
}

// releaseTags are the build tags of the desktop window in a release. A
// build without them, such as make app's, keeps the developer tools.
const releaseTags = "production"

func build(t target, dir, pkg, out, ld string, cgo bool, tags string) error {
	cmd := exec.Command("go", buildArgs(pkg, out, ld, tags)...)
	cmd.Dir = dir
	enabled := "0"
	if cgo {
		enabled = "1"
	}
	cmd.Env = append(os.Environ(), "GOOS="+t.os, "GOARCH="+t.arch, "CGO_ENABLED="+enabled)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("building %s: %w", filepath.Base(out), err)
	}
	return nil
}

// buildArgs are go's arguments to build pkg into out.
func buildArgs(pkg, out, ld, tags string) []string {
	args := []string{"build", "-trimpath", "-ldflags", ld}
	if tags != "" {
		args = append(args, "-tags", tags)
	}
	return append(args, "-o", out, pkg)
}

// checkTags makes sure the program at path was built with tags, as go
// version -m reads them from the program itself.
func checkTags(path, tags string) error {
	out, err := exec.Command("go", "version", "-m", path).Output()
	if err != nil {
		return fmt.Errorf("reading the build settings of %s: %w", filepath.Base(path), err)
	}
	if got := tagsOf(string(out)); got != tags {
		return fmt.Errorf("%s was built with -tags=%s, not -tags=%s", filepath.Base(path), got, tags)
	}
	return nil
}

// tagsOf gives the build tags go version -m's report names, as -tags takes
// them, or "" for a build without.
func tagsOf(report string) string {
	for _, line := range strings.Split(report, "\n") {
		if f := strings.Fields(line); len(f) == 2 && f[0] == "build" && strings.HasPrefix(f[1], "-tags=") {
			return strings.TrimPrefix(f[1], "-tags=")
		}
	}
	return ""
}

// winres writes the Windows resources of both programs for this release.
func winres(t target) error {
	cmd := exec.Command("go", "run", "./ide/build/winres", "-version", t.version, "-arch", t.arch)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("writing the Windows resources: %w", err)
	}
	return nil
}

// removeWinres takes the resources away again, so that they cannot go into a
// later build with another version.
func removeWinres() {
	for _, dir := range []string{"ide/cmd/flockdeck", "ide/cmd/flockdeck-app"} {
		files, _ := filepath.Glob(filepath.Join(dir, "rsrc_windows_*.syso"))
		for _, f := range files {
			os.Remove(f)
		}
	}
}

// mode is the file mode in an archive: programs and scripts keep the execute
// bit.
func mode(path string) int64 {
	if filepath.Ext(path) == ".sh" {
		return 0o755
	}
	if ext := filepath.Ext(path); ext == "" && filepath.Base(path) != "LICENSE" || ext == ".exe" {
		return 0o755
	}
	return 0o644
}

// read is an entry's bytes, none for a directory.
func (e entry) read() ([]byte, error) {
	if e.isDir() {
		return nil, nil
	}
	return os.ReadFile(e.src)
}

func writeZip(path string, files []entry) error {
	return writeArchive(path, func(w io.Writer) error {
		z := zip.NewWriter(w)
		for _, f := range files {
			data, err := f.read()
			if err != nil {
				return err
			}
			h := &zip.FileHeader{Name: f.name, Method: zip.Deflate}
			if f.isDir() {
				h.Method = zip.Store
				h.SetMode(os.ModeDir | os.FileMode(f.mode))
			} else {
				h.SetMode(os.FileMode(f.mode))
			}
			e, err := z.CreateHeader(h)
			if err != nil {
				return err
			}
			if _, err := e.Write(data); err != nil {
				return err
			}
		}
		return z.Close()
	})
}

func writeTarGz(path string, files []entry) error {
	return writeArchive(path, func(w io.Writer) error {
		g := gzip.NewWriter(w)
		tw := tar.NewWriter(g)
		for _, f := range files {
			data, err := f.read()
			if err != nil {
				return err
			}
			h := &tar.Header{Name: f.name, Mode: f.mode, Size: int64(len(data)), Typeflag: tar.TypeReg}
			if f.isDir() {
				h.Typeflag = tar.TypeDir
			}
			if err := tw.WriteHeader(h); err != nil {
				return err
			}
			if _, err := tw.Write(data); err != nil {
				return err
			}
		}
		return errors.Join(tw.Close(), g.Close())
	})
}

func writeArchive(path string, fill func(io.Writer) error) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	err = errors.Join(fill(f), f.Close())
	if err != nil {
		os.Remove(path)
	}
	return err
}
