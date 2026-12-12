// Package whatsnew answers what changed in the release the host runs: the
// notes written for it, which a window offers once after an update.
package whatsnew

import (
	"context"
	"io/fs"
	"regexp"
	"strings"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

// Notes is where a release's notes are read.
type Notes interface {
	// Of is the notes of version, such as 1.0.14, as Markdown, and false when
	// there are none.
	Of(version string) (string, bool)
}

// maxNotes bounds the notes sent; a release's notes are a few kilobytes.
const maxNotes = 64 << 10

// release is a released version: a development build has none.
var release = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)

// Named is the release version names, as 1.0.14, whether it is given as
// 1.0.14, v1.0.14 or ide-v1.0.14, and "" when it names no release.
func Named(version string) string {
	v := strings.TrimPrefix(strings.TrimPrefix(version, "ide-"), "v")
	if !release.MatchString(v) {
		return ""
	}
	return v
}

// Files reads the notes from files named as docs/releases names them,
// v1.0.14.md.
type Files struct{ FS fs.FS }

var _ Notes = Files{}

// Of reads v<version>.md.
func (f Files) Of(version string) (string, bool) {
	v := Named(version)
	if v == "" {
		return "", false
	}
	data, err := fs.ReadFile(f.FS, "v"+v+".md")
	if err != nil || len(data) == 0 || len(data) > maxNotes {
		return "", false
	}
	return string(data), true
}

// Register answers app.whatsNew with the notes of version, the host's own,
// for any device: a window shows them once after an update.
func Register(srv *api.Server, version string, n Notes) {
	srv.Handle("app.whatsNew", api.Func(func(context.Context, *api.Conn, proto.Empty) (proto.WhatsNew, error) {
		notes, _ := n.Of(version)
		return proto.WhatsNew{Version: Named(version), Notes: notes}, nil
	}))
}
