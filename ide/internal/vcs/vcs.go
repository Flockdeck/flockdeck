package vcs

import (
	"context"
	"errors"
	"path/filepath"
	"strings"

	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// maxStatus bounds what git status may write before the listing is refused.
const maxStatus = 8 << 20

// detailLines is how much of git's own output an error carries.
const detailLines = 20

func coded(code proto.Code, message string) error {
	return &proto.Error{Code: code, Message: message}
}

// gitFailed is a failure of git, with its own words.
func gitFailed(err error) error {
	var pe *proto.Error
	if err == nil || errors.As(err, &pe) {
		return err
	}
	lines := strings.Split(strings.TrimSpace(gitx.ErrorOutput(err)), "\n")
	if len(lines) > detailLines {
		lines = lines[:detailLines]
	}
	return &proto.Error{Code: proto.CodeGit, Message: err.Error(), Detail: strings.Join(lines, "\n")}
}

// repo returns dir's path inside its repository, "" at the top and otherwise
// ending in a slash.
func repo(ctx context.Context, dir string) (string, error) {
	out, err := gitx.ReadOnly(ctx, dir, "rev-parse", "--is-inside-work-tree", "--show-prefix")
	if err != nil {
		// git's words for it change with its language, so it is asked again.
		if !gitx.IsRepo(dir) {
			return "", coded(proto.CodeNotFound, "this folder is not a git repository")
		}
		return "", gitFailed(err)
	}
	inside, prefix, _ := strings.Cut(out, "\n")
	if strings.TrimSpace(inside) != "true" {
		return "", coded(proto.CodeNotFound, "this folder is not a git working tree")
	}
	return strings.TrimRight(prefix, "\r\n"), nil
}

// checkPath refuses a path that is not a plain relative path inside the
// checkout and outside git's own folder.
func checkPath(path string) error {
	if files.NotUTF8(path) {
		return coded(proto.CodeInvalid, files.NotUTF8Message)
	}
	ok := path != "" && !strings.ContainsAny(path, "\x00\\") && filepath.IsLocal(filepath.FromSlash(path)) && filepath.ToSlash(filepath.Clean(path)) == strings.TrimSuffix(path, "/") && path != "."
	for part := range strings.SplitSeq(path, "/") {
		// Windows reads ".git. " as ".git".
		if strings.EqualFold(strings.TrimRight(part, ". "), ".git") {
			ok = false
		}
	}
	if !ok {
		return coded(proto.CodeInvalid, "not a path inside the checkout: "+path)
	}
	return nil
}

// literal makes git read a path as a name and not as a pattern.
func literal(path string) string { return ":(literal)" + path }
