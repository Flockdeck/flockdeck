package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// plistDict reads a plist's top dictionary into key and value pairs, the
// value of a boolean being its element name.
func plistDict(t *testing.T, data []byte) map[string]string {
	t.Helper()
	d := xml.NewDecoder(bytes.NewReader(data))
	d.Strict = true
	got := map[string]string{}
	key := ""
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			return got
		}
		if err != nil {
			t.Fatalf("the plist is not well formed: %v", err)
		}
		start, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch start.Name.Local {
		case "key", "string":
			var text string
			if err := d.DecodeElement(&text, &start); err != nil {
				t.Fatal(err)
			}
			if start.Name.Local == "key" {
				key = text
			} else {
				got[key] = text
			}
		case "true", "false":
			got[key] = start.Name.Local
		}
	}
}

// The bundle tells macOS what the app is: the identifier notifications and
// the badge need, the program to run, its icon and the release's version.
func TestTheBundleNamesTheAppAndItsVersion(t *testing.T) {
	// macOS reads only numbers and dots: a pre-release or build suffix goes.
	for tag, version := range map[string]string{"v1.2.3": "1.2.3", "v1.3.0-rc.1": "1.3.0", "v1.4.0+build.7": "1.4.0", "1.5.2": "1.5.2"} {
		got := plistDict(t, infoPlist(tag))
		want := map[string]string{
			"CFBundleIdentifier":           "ai.flockdeck.app",
			"CFBundleExecutable":           "flockdeck-app",
			"CFBundleName":                 "Flockdeck",
			"CFBundleIconFile":             "Flockdeck",
			"CFBundlePackageType":          "APPL",
			"CFBundleShortVersionString":   version,
			"CFBundleVersion":              version,
			"NSUserNotificationAlertStyle": "banner",
			"LSUIElement":                  "false",
			"NSHighResolutionCapable":      "true",
		}
		for k, v := range want {
			if got[k] != v {
				t.Errorf("%s: %s is %q, want %q", tag, k, got[k], v)
			}
		}
	}
}

// A macOS release carries the window and the host inside Flockdeck.app,
// signed once it is whole, each program once, so the updater (which takes a
// program by its name) finds both. Other systems keep their programs at the
// top, as does a macOS release without the window.
func TestTheMacArchivesHoldTheAppBundle(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	host, app := write("flockdeck", "host"), write("flockdeck-app", "window")
	extras := []string{write("LICENSE", "licence"), write("ai.flockdeck.host.plist", "agent")}
	mac := target{version: "v1.2.3", os: "darwin", arch: "arm64"}
	out := filepath.Join(dir, "bin")
	if err := os.Mkdir(out, 0o755); err != nil {
		t.Fatal(err)
	}
	var signed []string
	sign := func(bundle string) error {
		if _, err := os.Stat(filepath.Join(bundle, "Contents", "MacOS", "flockdeck")); err != nil {
			t.Errorf("signed before the host was in the bundle: %v", err)
		}
		signed = append(signed, bundle)
		return nil
	}
	entries, err := programs(mac, out, host, app, []byte("icon"), sign)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(out, "Flockdeck.app"); !slices.Equal(signed, []string{want}) {
		t.Errorf("signed %q, want %s", signed, want)
	}
	for _, x := range extras {
		entries = append(entries, file(x))
	}
	if !entries[0].isDir() || entries[0].name != "Flockdeck.app/" {
		t.Errorf("the archive starts with %q, not the bundle's folder", entries[0].name)
	}

	for _, ext := range mac.archives() {
		archive := filepath.Join(dir, mac.name(ext))
		if ext == ".zip" {
			err = writeZip(archive, entries)
		} else {
			err = writeTarGz(archive, entries)
		}
		if err != nil {
			t.Fatal(err)
		}
		got := readArchive(t, archive)
		want := map[string]archived{
			"Flockdeck.app/":                                  {0o755, ""},
			"Flockdeck.app/Contents/":                         {0o755, ""},
			"Flockdeck.app/Contents/MacOS/":                   {0o755, ""},
			"Flockdeck.app/Contents/Resources/":               {0o755, ""},
			"Flockdeck.app/Contents/Info.plist":               {0o644, string(infoPlist("v1.2.3"))},
			"Flockdeck.app/Contents/MacOS/flockdeck-app":      {0o755, "window"},
			"Flockdeck.app/Contents/MacOS/flockdeck":          {0o755, "host"},
			"Flockdeck.app/Contents/Resources/Flockdeck.icns": {0o644, "icon"},
			"LICENSE":                 {0o644, "licence"},
			"ai.flockdeck.host.plist": {0o644, "agent"},
		}
		if len(got) != len(want) {
			t.Errorf("%s holds %v", ext, got)
		}
		for name, w := range want {
			if g, ok := got[name]; !ok || g != w {
				t.Errorf("%s: %s is %+v, want %+v", ext, name, g, w)
			}
		}
		for _, program := range []string{"flockdeck", "flockdeck-app"} {
			n := 0
			for name := range got {
				if !strings.HasSuffix(name, "/") && path.Base(name) == program {
					n++
				}
			}
			if n != 1 {
				t.Errorf("%s holds %d files named %s", ext, n, program)
			}
		}
	}

	never := func(string) error { t.Error("signed a release with no bundle"); return nil }
	for _, c := range []struct {
		t    target
		app  string
		want []string
	}{
		{target{version: "v1.2.3", os: "linux", arch: "amd64"}, app, []string{"flockdeck", "flockdeck-app"}},
		{mac, "", []string{"flockdeck"}},
	} {
		got, err := programs(c.t, t.TempDir(), host, c.app, nil, never)
		var names []string
		for _, e := range got {
			names = append(names, e.name)
		}
		if err != nil || !slices.Equal(names, c.want) {
			t.Errorf("%s with window %q holds %q (%v)", c.t.os, c.app, names, err)
		}
	}
}

type archived struct {
	mode int64
	body string
}

func readArchive(t *testing.T, archive string) map[string]archived {
	t.Helper()
	got := map[string]archived{}
	if filepath.Ext(archive) == ".zip" {
		z, err := zip.OpenReader(archive)
		if err != nil {
			t.Fatal(err)
		}
		defer z.Close()
		for _, f := range z.File {
			r, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			body, _ := io.ReadAll(r)
			r.Close()
			got[f.Name] = archived{int64(f.Mode().Perm()), string(body)}
		}
		return got
	}
	f, err := os.Open(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	g, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(g)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return got
		}
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(tr)
		got[h.Name] = archived{h.Mode, string(body)}
	}
}

// The icon file holds a PNG of each size macOS asks for, made from the one
// 512 pixel icon, and keeps a transparent edge transparent.
func TestTheIconHasEverySize(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 512, 512))
	for y := 0; y < 512; y++ {
		for x := 256; x < 512; x++ {
			src.Set(x, y, color.NRGBA{R: 200, G: 100, B: 50, A: 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, src); err != nil {
		t.Fatal(err)
	}
	out, err := icns(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if string(out[:4]) != "icns" || int(binary.BigEndian.Uint32(out[4:8])) != len(out) {
		t.Fatalf("the header is %q %d for %d bytes", out[:4], binary.BigEndian.Uint32(out[4:8]), len(out))
	}
	sizes := map[string]int{}
	for rest := out[8:]; len(rest) > 0; {
		kind, n := string(rest[:4]), int(binary.BigEndian.Uint32(rest[4:8]))
		img, err := png.Decode(bytes.NewReader(rest[8:n]))
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		sizes[kind] = img.Bounds().Dx()
		if c := color.NRGBAModel.Convert(img.At(0, 0)).(color.NRGBA); c.A != 0 {
			t.Errorf("%s: the transparent half is %v", kind, c)
		}
		w := img.Bounds().Dx()
		if c := color.NRGBAModel.Convert(img.At(w-1, 0)).(color.NRGBA); c != (color.NRGBA{R: 200, G: 100, B: 50, A: 255}) {
			t.Errorf("%s: the solid half is %v", kind, c)
		}
		rest = rest[n:]
	}
	for _, s := range icnsSizes {
		if sizes[s.kind] != s.size {
			t.Errorf("%s is %d pixels, want %d", s.kind, sizes[s.kind], s.size)
		}
	}

	small := image.NewNRGBA(image.Rect(0, 0, 256, 256))
	b.Reset()
	_ = png.Encode(&b, small)
	if _, err := icns(b.Bytes()); err == nil {
		t.Error("a 256 pixel icon was taken")
	}
}

// The icon the release uses makes a valid icon file.
func TestTheAppIconMakesAnIconFile(t *testing.T) {
	src, err := os.ReadFile("../appicon.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := icns(src); err != nil {
		t.Fatal(err)
	}
}
