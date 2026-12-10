package lsp

import (
	"net/url"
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
