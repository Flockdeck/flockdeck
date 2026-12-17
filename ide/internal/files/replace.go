package files

import (
	"bytes"
	"context"
	"errors"
	"path"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

// Replacement is a search, and what each of its matches becomes.
type Replacement struct {
	Query
	With string
}

// ReplacementOf is the replacement a client asks for.
func ReplacementOf(p proto.ReplacePreviewParams) Replacement {
	return Replacement{Query: QueryOf(p.SearchParams), With: p.Replacement}
}

// Cut lengths of a preview's line around a match, in bytes.
const (
	previewBefore = 80
	previewText   = 200
	previewAfter  = 120
)

type replacer struct {
	search
	with  []byte
	regex bool
}

func newReplacer(r Replacement) (*replacer, error) {
	s, err := compile(r.Query)
	if err != nil {
		return nil, err
	}
	if len(r.With) > maxQuery || strings.ContainsAny(r.With, "\r\n") {
		return nil, api.Errorf(proto.CodeInvalid, "replace with at most %d bytes on one line", maxQuery)
	}
	with := r.With
	if r.Regex {
		with = groupsTemplate(with)
	}
	return &replacer{search: s, with: []byte(with), regex: r.Regex}, nil
}

// groupsTemplate reads $1 as group 1 followed by what comes after, as
// editors do. regexp.Expand alone would read "$1x" as a group named "1x".
func groupsTemplate(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '$' || i+1 == len(s) {
			b.WriteByte(s[i])
			continue
		}
		if s[i+1] == '$' {
			b.WriteString("$$")
			i++
			continue
		}
		j := i + 1
		for j < len(s) && '0' <= s[j] && s[j] <= '9' {
			j++
		}
		if j == i+1 {
			b.WriteByte('$')
			continue
		}
		b.WriteString("${" + s[i+1:j] + "}")
		i = j - 1
	}
	return b.String()
}

// lineMatches is how many matches of a line are looked at, empty or not: a
// long line of one-letter matches would otherwise take hundreds of MB. It is
// the same for a preview and a replace, so that both number a line's matches
// alike; a number that depended on how many are still wanted would miss a
// match behind empty ones, as a pattern such as \bx* finds at each word's edge.
const lineMatches = 2*proto.MaxReplaceMatches + 1

// spans is the first limit matches in line that have some text, each as the
// indexes of the match and its groups.
func (x *replacer) spans(line []byte, limit int) [][]int {
	if limit <= 0 {
		return nil
	}
	var out [][]int
	for _, m := range x.re.FindAllSubmatchIndex(line, lineMatches) {
		if m[1] > m[0] && len(out) < limit && x.hit(line, m) {
			out = append(out, m)
		}
	}
	return out
}

// errReplacedTooLarge refuses a replacement that would make a file larger
// than the editor saves.
var errReplacedTooLarge = api.Errorf(proto.CodeTooLarge, "the replacement would make the file too large")

// replacing is what the match m in line becomes. A replacement that could be
// larger than a file the editor saves is refused before it is built: each $
// in it can stand for the longest group of the match.
func (x *replacer) replacing(line []byte, m []int) ([]byte, error) {
	if !x.regex {
		return x.with, nil
	}
	group := 0
	for i := 0; i+1 < len(m); i += 2 {
		group = max(group, m[i+1]-m[i])
	}
	if len(x.with)+bytes.Count(x.with, []byte("$"))*group > proto.MaxFileSize {
		return nil, errReplacedTooLarge
	}
	return x.re.Expand(nil, x.with, line, m), nil
}

// eachLine calls each with every line of data, numbered as a search numbers
// them, without its ending, and with the ending to put back.
func eachLine(data []byte, each func(line, end []byte)) {
	for len(data) > 0 {
		i := bytes.IndexByte(data, '\n')
		line, end := data, []byte(nil)
		if i >= 0 {
			line, end = data[:i], data[i:i+1]
		}
		if n := len(line); n > 0 && line[n-1] == '\r' {
			line, end = line[:n-1], data[n-1:n-1+1+len(end)]
		}
		each(line, end)
		data = data[len(line)+len(end):]
	}
}

// PreviewReplace lists every match of r in the checkout at dir, and what it
// would become, up to MaxReplaceMatches. Files a search skips are skipped.
func PreviewReplace(ctx context.Context, dir string, r Replacement) (proto.ReplacePreview, error) {
	out := proto.ReplacePreview{Files: []proto.ReplaceFile{}}
	x, err := newReplacer(r)
	if err != nil {
		return out, err
	}
	total := 0
	var tooLarge error
	err = eachTextFile(ctx, dir, x.in(nil), func(p string, data []byte) (bool, error) {
		f := proto.ReplaceFile{Path: shown(p), Version: Version(data)}
		n := 0
		eachLine(data, func(line, _ []byte) {
			n++
			for _, m := range x.spans(line, proto.MaxReplaceMatches-total+1) {
				if total == proto.MaxReplaceMatches || tooLarge != nil {
					out.Truncated = true
					return
				}
				with, err := x.replacing(line, m)
				if err != nil {
					tooLarge = err
					return
				}
				f.Matches = append(f.Matches, proto.ReplaceMatch{
					Line:   n,
					Col:    column(line[:m[0]]),
					Before: tail(line[:m[0]], previewBefore),
					Text:   head(line[m[0]:m[1]], previewText),
					After:  head(line[m[1]:], previewAfter),
					With:   head(with, previewText),
				})
				total++
			}
		})
		if tooLarge != nil {
			return true, tooLarge
		}
		if len(f.Matches) > 0 {
			out.Files = append(out.Files, f)
		}
		return out.Truncated, nil
	})
	if errors.Is(err, context.Canceled) {
		err = nil
	}
	return out, err
}

// Keep records a version of a file and gives its id, or "" when it is not
// kept. History.Keeping makes one.
type Keep func(rel string, data []byte, by proto.HistoryAuthor) string

// Replace replaces the matches picked from a preview of r, file by file. A
// file is left as it was, and listed with the reason, when it changed since
// the preview read it or cannot be written. A cancelled ctx stops it before
// the next file. keep, if not nil, is given each file as it was read and as
// it was written, and the versions it names are the result's Before and After.
func Replace(ctx context.Context, dir string, r Replacement, picks []proto.ReplacePick, keep Keep) (proto.ReplaceResult, error) {
	res := proto.ReplaceResult{Replaced: []proto.ReplacedFile{}, Refused: []proto.RefusedFile{}}
	x, err := newReplacer(r)
	if err != nil {
		return res, err
	}
	for _, pick := range picks {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		n, before, after, err := replaceIn(dir, x, pick, keep)
		if err != nil {
			res.Refused = append(res.Refused, proto.RefusedFile{Path: pick.Path, Reason: reason(err)})
			continue
		}
		f := proto.ReplacedFile{Path: pick.Path, Count: n}
		if before != "" && after != "" && before != after {
			f.Before, f.After = before, after
		}
		res.Replaced = append(res.Replaced, f)
	}
	return res, nil
}

// replaceIn replaces in one file, and gives the versions keep named for it
// before and after.
func replaceIn(dir string, x *replacer, pick proto.ReplacePick, keep Keep) (n int, before, after string, _ error) {
	data, version, err := Read(dir, pick.Path)
	if err != nil {
		return 0, "", "", fsError(err)
	}
	if version != pick.Version {
		return 0, "", "", api.Errorf(proto.CodeConflict, "it changed since the preview")
	}
	picked := slices.Compact(slices.Sorted(slices.Values(pick.Matches)))
	if len(picked) == 0 {
		return 0, "", "", api.Errorf(proto.CodeInvalid, "no match was picked")
	}
	var out bytes.Buffer
	var failed error
	at := 0 // the place of the next match in the file's list
	eachLine(data, func(line, end []byte) {
		if failed != nil {
			return
		}
		from := 0
		// Matches after the last one picked are not looked for.
		for _, m := range x.spans(line, picked[len(picked)-1]-at+1) {
			if _, ok := slices.BinarySearch(picked, at); ok {
				with, err := x.replacing(line, m)
				if err == nil && out.Len()+m[0]-from+len(with) > proto.MaxFileSize {
					err = errReplacedTooLarge
				}
				if err != nil {
					failed = err
					return
				}
				out.Write(line[from:m[0]])
				out.Write(with)
				from = m[1]
			}
			at++
		}
		out.Write(line[from:])
		out.Write(end)
	})
	if failed != nil {
		return 0, "", "", failed
	}
	if picked[0] < 0 || picked[len(picked)-1] >= at {
		return 0, "", "", api.Errorf(proto.CodeInvalid, "a picked match is not in the file")
	}
	rel := path.Clean(pick.Path)
	if keep != nil {
		before = keep(rel, data, proto.HistoryAuthor{})
	}
	// Write reads the file again under its lock, so a change made since the
	// read above is refused too: data is what was replaced, and out what
	// replaced it, whatever writes the file before or after.
	if err := Write(dir, pick.Path, version, out.Bytes()); err != nil {
		return 0, "", "", fsError(err)
	}
	if keep != nil {
		after = keep(rel, out.Bytes(), proto.HistoryAuthor{Kind: proto.AuthorYou})
	}
	return len(picked), before, after, nil
}

// reason is an error as the user is told it, beside the file's name.
func reason(err error) string {
	var coded *proto.Error
	if errors.As(err, &coded) {
		if coded.Code == proto.CodeConflict && coded.Message == "the file changed on disk" {
			return "it changed since the preview"
		}
		return coded.Message
	}
	return "it could not be read or written"
}

// head is the start of b, at most n bytes, cut at a character.
func head(b []byte, n int) string {
	if len(b) > n {
		for n > 0 && !utf8.RuneStart(b[n]) {
			n--
		}
		b = b[:n]
	}
	return strings.ToValidUTF8(string(b), "�")
}

// tail is the end of b, at most n bytes, cut at a character.
func tail(b []byte, n int) string {
	if len(b) > n {
		start := len(b) - n
		for start < len(b) && !utf8.RuneStart(b[start]) {
			start++
		}
		b = b[start:]
	}
	return strings.ToValidUTF8(string(b), "�")
}
