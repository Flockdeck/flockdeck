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
// folder and ** crosses folders. [abc], [a-z] and [!a-z] or [^a-z] match one
// character of a class, or not of it; a [ with no ] after it is itself.
// Letter case is not told apart. With no glob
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
		re, err := globPattern(g)
		if err != nil {
			return m, api.Errorf(proto.CodeInvalid, "the file mask's %q is not a glob: a [ ] class's ranges go from low to high, such as [0-9]", g)
		}
		if out {
			m.exclude = append(m.exclude, re)
		} else {
			m.include = append(m.include, re)
		}
	}
	return m, nil
}

// globPattern is g as a pattern of the path it is matched against.
func globPattern(g string) (*regexp.Regexp, error) {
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
		case g[i] == '[' && classEnd(g, i) > 0:
			end := classEnd(g, i)
			b.WriteString(class(g[i+1 : end]))
			i = end
		default:
			b.WriteString(regexp.QuoteMeta(g[i : i+1]))
		}
	}
	b.WriteString("$")
	return regexp.Compile(b.String())
}

// classEnd is where the class that starts at g[i], a [, ends: its ], or 0
// if it has none. A ] first in the class, after any ! or ^, is one of its
// characters.
func classEnd(g string, i int) int {
	j := i + 1
	if j < len(g) && (g[j] == '!' || g[j] == '^') {
		j++
	}
	if j < len(g) && g[j] == ']' {
		j++
	}
	if k := strings.IndexByte(g[j:], ']'); k >= 0 {
		return j + k
	}
	return 0
}

// class is a glob class's inside as a regexp class. Not this class is not a
// / either, as * and ? never are.
func class(in string) string {
	var b strings.Builder
	b.WriteString("[")
	if rest, ok := strings.CutPrefix(in, "!"); ok {
		in = rest
		b.WriteString("^/")
	} else if rest, ok := strings.CutPrefix(in, "^"); ok {
		in = rest
		b.WriteString("^/")
	}
	for _, r := range in {
		if strings.ContainsRune(`\[]^`, r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	b.WriteString("]")
	return b.String()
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
