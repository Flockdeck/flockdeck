package lsp

import (
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/jmwri/flockdeck/ide/internal/files"
)

func toURI(path string) string {
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p // a drive letter
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}

func fromURI(uri string) (string, bool) {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" || u.Host != "" && u.Host != "localhost" {
		return "", false
	}
	p := u.Path
	if runtime.GOOS == "windows" && len(p) >= 3 && p[0] == '/' && p[2] == ':' {
		p = strings.ToUpper(p[1:2]) + p[2:]
	}
	return filepath.Clean(filepath.FromSlash(p)), true
}

// relative is a file URI as a path of the checkout at dir, or the absolute path
// and false for one outside it.
func relative(dir, uri string) (string, bool) {
	path, ok := fromURI(uri)
	if !ok {
		return uri, false
	}
	// A checkout opened through a junction is matched by its real folder,
	// which is how a server may name its files.
	if rel, err := files.Inside(dir, path); err == nil && rel != "." && filepath.IsLocal(rel) {
		return filepath.ToSlash(rel), true
	}
	return path, false
}

// caseless is whether the file system takes Foo and foo to be one name.
var caseless = runtime.GOOS == "windows" || runtime.GOOS == "darwin"

// onDisk is the checkout path p with each name as the folder holds it, where
// the file system ignores letter case, so that one file is one document
// whatever case a client names it in. p is returned as it is when a folder
// cannot be read or has no such name.
func onDisk(dir, p string) string {
	if !caseless {
		return p
	}
	parts := strings.Split(p, "/")
	at := dir
	for i, part := range parts {
		entries, err := os.ReadDir(at)
		if err != nil {
			return p
		}
		name := ""
		for _, e := range entries {
			if e.Name() == part {
				name = part
				break
			}
			if name == "" && strings.EqualFold(e.Name(), part) {
				name = e.Name()
			}
		}
		if name == "" {
			return p
		}
		parts[i] = name
		at = filepath.Join(at, name)
	}
	return strings.Join(parts, "/")
}
