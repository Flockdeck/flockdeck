package files

import (
	"path"
	"regexp"
	"strings"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

// fileMask is the files a search looks in: comma-separated globs, those that
// start with ! leaving files out. A glob with a / is matched against the
// path from the checkout's root, one without it against the file's name, and
// one that ends in / takes everything under that folder. * and ? stay in one
// folder and ** crosses folders. Letter case is not told apart. With no glob
// that puts files in, every file is in unless one leaves it out.
type fileMask struct {
	include, exclude []*regexp.Regexp
}

var errMask = api.Errorf(proto.CodeInvalid, "a file mask is up to %d globs in %d bytes", proto.MaxMaskGlobs, proto.MaxMaskBytes)

func parseMask(s string) (fileMask, error) {
	var m fileMask
	if len(s) > proto.MaxMaskBytes {
		return m, errMask
	}
	n := 0
	for _, g := range strings.Split(s, ",") {
		g = strings.TrimSpace(g)
		out := false
		if rest, ok := strings.CutPrefix(g, "!"); ok {
			g, out = strings.TrimSpace(rest), true
		}
		if g == "" {
			continue
		}
		if n++; n > proto.MaxMaskGlobs {
			return m, errMask
		}
		if out {
			m.exclude = append(m.exclude, globPattern(g))
		} else {
			m.include = append(m.include, globPattern(g))
		}
	}
	return m, nil
}

// globPattern is g as a pattern of the path it is matched against.
func globPattern(g string) *regexp.Regexp {
	g = strings.TrimPrefix(strings.TrimPrefix(g, "./"), "/")
	if strings.HasSuffix(g, "/") {
		g += "**"
	}
	var b strings.Builder
	b.WriteString("(?i)^")
	if !strings.Contains(g, "/") {
		b.WriteString("(?:.*/)?")
	}
	for i := 0; i < len(g); i++ {
		switch {
		case strings.HasPrefix(g[i:], "**/"):
			b.WriteString("(?:.*/)?")
			i += 2
		case strings.HasPrefix(g[i:], "**"):
			b.WriteString(".*")
			i++
		case g[i] == '*':
			b.WriteString("[^/]*")
		case g[i] == '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(g[i : i+1]))
		}
	}
	b.WriteString("$")
	return regexp.MustCompile(b.String())
}

// leavesOut says if the file at the checkout-relative path rel is not looked in.
func (m fileMask) leavesOut(rel string) bool {
	rel = path.Clean(rel)
	matches := func(list []*regexp.Regexp) bool {
		for _, re := range list {
			if re.MatchString(rel) {
				return true
			}
		}
		return false
	}
	return len(m.include) > 0 && !matches(m.include) || matches(m.exclude)
}
