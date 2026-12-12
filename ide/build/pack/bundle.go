package main

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

// The macOS app bundle. macOS gives notifications, the dock badge and the
// menu-bar icon only to a program that runs from a bundle with an
// identifier, so the window ships as Flockdeck.app. The host sits beside the
// window in Contents/MacOS: the window starts the host it finds beside itself,
// and the updater replaces each program where it finds it.
const (
	bundleName = "Flockdeck.app"
	// bundleID is the identifier macOS knows the app by. It is the window's
	// single-instance ID too (ide/cmd/flockdeck-app).
	bundleID = "ai.flockdeck.app"
	// bundleIcon is the icon's file name in Contents/Resources, and
	// CFBundleIconFile without its extension.
	bundleIcon = "Flockdeck"
)

// bundleVersion is the release's version as macOS wants it: numbers and
// dots, so v1.2.3-rc.1 and v1.2.3+build.7 are 1.2.3.
func bundleVersion(tag string) string {
	v := strings.TrimPrefix(tag, "v")
	if i := strings.IndexFunc(v, func(r rune) bool { return r != '.' && (r < '0' || r > '9') }); i >= 0 {
		v = v[:i]
	}
	return v
}

// infoPlist is the bundle's Contents/Info.plist for a release.
func infoPlist(tag string) []byte {
	v := bundleVersion(tag)
	keys := []struct{ key, value string }{
		{"CFBundleDevelopmentRegion", "en"},
		{"CFBundleExecutable", "flockdeck-app"},
		{"CFBundleIconFile", bundleIcon},
		{"CFBundleIdentifier", bundleID},
		{"CFBundleInfoDictionaryVersion", "6.0"},
		{"CFBundleName", "Flockdeck"},
		{"CFBundleDisplayName", "Flockdeck"},
		{"CFBundlePackageType", "APPL"},
		{"CFBundleShortVersionString", v},
		{"CFBundleVersion", v},
		{"LSMinimumSystemVersion", "12.0"},
		{"LSApplicationCategoryType", "public.app-category.developer-tools"},
		// Notices show as banners, which leave on their own.
		{"NSUserNotificationAlertStyle", "banner"},
	}
	flags := []struct {
		key string
		on  bool
	}{
		// In the Dock and the app switcher while running.
		{"LSUIElement", false},
		{"NSHighResolutionCapable", true},
	}
	var b bytes.Buffer
	b.WriteString(xml.Header)
	b.WriteString(`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n")
	b.WriteString("<plist version=\"1.0\">\n<dict>\n")
	for _, k := range keys {
		fmt.Fprintf(&b, "\t<key>%s</key>\n\t<string>%s</string>\n", k.key, escape(k.value))
	}
	for _, f := range flags {
		fmt.Fprintf(&b, "\t<key>%s</key>\n\t<%t/>\n", f.key, f.on)
	}
	b.WriteString("</dict>\n</plist>\n")
	return b.Bytes()
}

func escape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// entry is one file or directory in an archive: its path there, its mode,
// and the file on disk it holds. A directory's name ends in a slash.
type entry struct {
	name string
	mode int64
	src  string
}

func (e entry) isDir() bool { return strings.HasSuffix(e.name, "/") }

// file is an entry for a file on disk, at the top of the archive.
func file(src string) entry {
	return entry{name: filepath.Base(src), mode: mode(src), src: src}
}

// programs are the entries of the built programs. app is empty without the
// window. On macOS the window comes as Flockdeck.app, written beside the
// programs in dir and given to sign before it is listed.
func programs(t target, dir, host, app string, icon []byte, sign func(bundle string) error) ([]entry, error) {
	if t.os != "darwin" || app == "" {
		entries := []entry{file(host)}
		if app != "" {
			entries = append(entries, file(app))
		}
		return entries, nil
	}
	bundle, err := writeBundle(dir, t.version, host, app, icon)
	if err != nil {
		return nil, err
	}
	if err := sign(bundle); err != nil {
		return nil, err
	}
	return bundleEntries(bundle)
}

// writeBundle writes Flockdeck.app in dir, in place of any there, and
// returns its path.
func writeBundle(dir, tag, host, app string, icon []byte) (string, error) {
	bundle := filepath.Join(dir, bundleName)
	if err := os.RemoveAll(bundle); err != nil {
		return "", err
	}
	contents := filepath.Join(bundle, "Contents")
	for _, d := range []string{"MacOS", "Resources"} {
		if err := os.MkdirAll(filepath.Join(contents, d), 0o755); err != nil {
			return "", err
		}
	}
	files := []struct {
		path string
		data func() ([]byte, error)
	}{
		{filepath.Join(contents, "Info.plist"), func() ([]byte, error) { return infoPlist(tag), nil }},
		{filepath.Join(contents, "Resources", bundleIcon+".icns"), func() ([]byte, error) { return icon, nil }},
		{filepath.Join(contents, "MacOS", "flockdeck-app"), func() ([]byte, error) { return os.ReadFile(app) }},
		{filepath.Join(contents, "MacOS", "flockdeck"), func() ([]byte, error) { return os.ReadFile(host) }},
	}
	for _, f := range files {
		data, err := f.data()
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(f.path, data, 0o755); err != nil {
			return "", err
		}
	}
	return bundle, nil
}

// bundleEntries lists the bundle at path, each directory before what it
// holds, with the programs in Contents/MacOS executable.
func bundleEntries(bundle string) ([]entry, error) {
	var entries []entry
	err := filepath.WalkDir(bundle, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(filepath.Dir(bundle), p)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		switch {
		case d.IsDir():
			entries = append(entries, entry{name: name + "/", mode: 0o755})
		case path.Dir(name) == bundleName+"/Contents/MacOS":
			entries = append(entries, entry{name: name, mode: 0o755, src: p})
		default:
			entries = append(entries, entry{name: name, mode: 0o644, src: p})
		}
		return nil
	})
	return entries, err
}

// adhocSign signs the bundle with no identity, the host inside it first, so
// that macOS sees one bundle whose parts all belong to it. A program built
// for Apple silicon carries a signature of its own from the linker, which
// does not cover the bundle around it. codesign is only on macOS, where the
// release's macOS archives are built.
func adhocSign(bundle string) error {
	if runtime.GOOS != "darwin" {
		return nil
	}
	for _, p := range []string{filepath.Join(bundle, "Contents", "MacOS", "flockdeck"), bundle} {
		cmd := exec.Command("codesign", "--force", "--sign", "-", p)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("signing %s: %w", filepath.Base(p), err)
		}
	}
	return nil
}
