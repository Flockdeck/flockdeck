package files

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// Files listed, at most: for the command box's names, and for a search, which
// streams what it finds and so needs no list kept short. Variables for tests.
var (
	maxListed   = 50000
	maxSearched = 1 << 20
)

const (
	maxLsFiles   = 16 << 20
	maxNameBytes = 900 << 10
	maxHitText   = 400
	maxQuery     = 1000
)

// listFiles returns the files under dir, relative with forward slashes. In a
// git checkout it leaves out what git ignores; elsewhere it leaves out only
// .git and node_modules.
//
// A folder that holds repositories rather than being one lists each of them
// as git does, and the files outside them as above. A worktree made beside a
// repository, whose .git is a file, is listed as git lists it too.
func listFiles(ctx context.Context, dir string, limit int) (paths []string, truncated bool, err error) {
	if gitx.IsRepo(dir) {
		return lsFiles(ctx, dir, limit)
	}
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		if err != nil {
			if p == dir {
				return err
			}
			return nil // an unreadable folder is skipped
		}
		if d.IsDir() {
			if p != dir && (isGitName(d.Name()) || d.Name() == "node_modules") {
				return fs.SkipDir
			}
			if _, err := os.Lstat(filepath.Join(p, ".git")); err == nil && p != dir {
				rel, err := filepath.Rel(dir, p)
				if err != nil {
					return err
				}
				inside, cut, err := lsFiles(ctx, p, limit-len(paths))
				if err != nil {
					return fs.SkipDir // a repository git cannot list is left out
				}
				for _, f := range inside {
					paths = append(paths, filepath.ToSlash(rel)+"/"+f)
				}
				if cut {
					truncated = true
					return fs.SkipAll
				}
				return fs.SkipDir
			}
			return nil
		}
		if len(paths) == limit {
			truncated = true
			return fs.SkipAll
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		paths = append(paths, filepath.ToSlash(rel))
		return nil
	})
	return paths, truncated, err
}

// lsFiles lists the files git has or would add in the repository at dir,
// sorted, at most limit of them.
func lsFiles(ctx context.Context, dir string, limit int) ([]string, bool, error) {
	out, err := gitx.ReadOnlyCapped(ctx, dir, maxLsFiles, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return nil, false, api.Errorf(proto.CodeGit, "git could not list the files")
	}
	truncated := len(out) >= maxLsFiles
	all := strings.Split(out, "\x00")
	all = all[:len(all)-1] // after the last NUL: nothing, or a cut name
	slices.Sort(all)
	all = slices.Compact(all) // a conflicted file is listed per stage
	if len(all) > limit {
		all, truncated = all[:limit], true
	}
	return all, truncated, nil
}

// Names lists the files of a checkout for the command box, without those a skip
// reports.
func Names(ctx context.Context, dir string, skip ...func(rel string) bool) (proto.NamesResult, error) {
	res := proto.NamesResult{Paths: []string{}}
	if err := refuse(dir, "."); err != nil {
		return res, err
	}
	hidden := newShield(dir)
	all, truncated, err := listFiles(ctx, dir, maxListed)
	if err != nil {
		return res, fsError(err)
	}
	res.Truncated = truncated
	size := 0
	for _, p := range all {
		if hidden.hides(p) || skipped(skip, p) {
			continue
		}
		if size += len(p) + 8; size > maxNameBytes {
			res.Truncated = true
			break
		}
		res.Paths = append(res.Paths, p)
	}
	return res, nil
}

// Query is what a search looks for.
type Query struct {
	Text          string
	CaseSensitive bool
	Regex         bool // Text is an RE2 pattern
	WholeWord     bool
	// Group, when not 0, is the group of a Regex whose start is a hit's
	// column, in place of the start of the match.
	Group int
	// Mask is the files to look in, as proto.SearchParams has it.
	Mask string
}

// QueryOf is the query a client asks for.
func QueryOf(p proto.SearchParams) Query {
	return Query{Text: p.Query, CaseSensitive: p.CaseSensitive, Regex: p.Regex, WholeWord: p.WholeWord, Mask: p.Mask}
}

func isWordByte(b byte) bool {
	return b == '_' || '0' <= b && b <= '9' || 'a' <= b && b <= 'z' || 'A' <= b && b <= 'Z'
}

// search is a query made ready: the pattern, and the files it looks in.
type search struct {
	re   *regexp.Regexp
	mask fileMask
}

// compile is the query made ready, or why it cannot be.
func compile(q Query) (search, error) {
	re, err := compilePattern(q)
	if err != nil {
		return search{}, err
	}
	mask, err := parseMask(q.Mask)
	return search{re, mask}, err
}

// in is the files of dir a search reads, as eachTextFile takes them.
func (s search) in(skip []func(string) bool) []func(string) bool {
	return append(slices.Clip(skip), s.mask.leavesOut)
}

// compilePattern is the query's text as a pattern, or why it cannot be one.
func compilePattern(q Query) (*regexp.Regexp, error) {
	if err := checkQuery(q.Text); err != nil {
		return nil, err
	}
	expr := regexp.QuoteMeta(q.Text)
	if q.Regex {
		expr = "(?:" + q.Text + ")"
	}
	if q.WholeWord {
		// Text that starts or ends with a symbol, such as "f(", has no word
		// boundary there to find.
		if q.Regex || isWordByte(q.Text[0]) {
			expr = `\b` + expr
		}
		if q.Regex || isWordByte(q.Text[len(q.Text)-1]) {
			expr += `\b`
		}
	}
	if !q.CaseSensitive {
		expr = "(?i)" + expr
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		if !q.Regex {
			return nil, api.Errorf(proto.CodeInvalid, "that text cannot be searched for")
		}
		return nil, api.Errorf(proto.CodeInvalid, "the pattern is not valid: %s", strings.TrimPrefix(err.Error(), "error parsing regexp: "))
	}
	if re.MatchString("") {
		return nil, api.Errorf(proto.CodeInvalid, "the pattern matches empty text, so it would match every line")
	}
	return re, nil
}

// Search writes a SearchHit of JSON per matching line to w, up to
// MaxSearchResults. Binary files, links and files over the size limit are
// skipped, as is what a skip reports. Cancelling ctx stops it.
func Search(ctx context.Context, dir string, q Query, w io.Writer, skip ...func(rel string) bool) error {
	s, err := compile(q)
	if err != nil {
		return err
	}
	re := s.re
	found := 0
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return eachTextFile(ctx, dir, s.in(skip), func(p string, data []byte) (bool, error) {
		lines := bufio.NewScanner(bytes.NewReader(data))
		lines.Buffer(nil, proto.MaxFileSize+1)
		for n := 1; lines.Scan(); n++ {
			line := lines.Bytes()
			at := match(re, line)
			if at == nil {
				continue
			}
			from := at[0]
			if q.Group > 0 {
				if g := re.FindSubmatchIndex(line); len(g) > 2*q.Group && g[2*q.Group] >= 0 {
					from = g[2*q.Group]
				}
			}
			hit := proto.SearchHit{Path: p, Line: n, Col: column(line[:from]), Text: excerpt(line, from)}
			if err := enc.Encode(hit); err != nil {
				return true, err
			}
			if found++; found == proto.MaxSearchResults {
				return true, nil
			}
		}
		return false, nil
	})
}

// eachTextFile calls each with the path and contents of every file a search
// reads, until it says to stop or fails. Binary files, links, files over the
// size limit, hidden files and what a skip reports are left out.
func eachTextFile(ctx context.Context, dir string, skip []func(string) bool, each func(p string, data []byte) (stop bool, err error)) error {
	if err := refuse(dir, "."); err != nil {
		return err
	}
	hidden := newShield(dir)
	paths, _, err := listFiles(ctx, dir, maxSearched)
	if err != nil {
		return fsError(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fsError(err)
	}
	defer root.Close()
	for _, p := range paths {
		if err := ctx.Err(); err != nil {
			return err
		}
		if hidden.hides(p) || skipped(skip, p) {
			continue
		}
		data, ok := readText(root, p)
		if !ok {
			continue
		}
		if stop, err := each(p, data); stop || err != nil {
			return err
		}
	}
	return nil
}

// readText is the contents of the regular text file at p, or false for
// anything a search leaves out.
func readText(root *os.Root, p string) ([]byte, bool) {
	local := filepath.FromSlash(p)
	if fi, err := root.Lstat(local); err != nil || !fi.Mode().IsRegular() || fi.Size() > proto.MaxFileSize {
		return nil, false
	}
	data, err := readRegular(root, local)
	if err != nil || bytes.IndexByte(data[:min(len(data), 8000)], 0) >= 0 {
		return nil, false
	}
	return data, true
}

// match is where re first matches some of line. A pattern such as \b or
// a|^ matches no text in places; such a place is no hit.
func match(re *regexp.Regexp, line []byte) []int {
	at := re.FindIndex(line)
	if at == nil || at[1] > at[0] {
		return at
	}
	for _, at := range re.FindAllIndex(line, -1) {
		if at[1] > at[0] {
			return at
		}
	}
	return nil
}

func skipped(skip []func(string) bool, p string) bool {
	return slices.ContainsFunc(skip, func(f func(string) bool) bool { return f(p) })
}

func checkQuery(q string) error {
	if q == "" || len(q) > maxQuery || strings.ContainsAny(q, "\r\n") {
		return api.Errorf(proto.CodeInvalid, "search for 1 to %d bytes on one line", maxQuery)
	}
	return nil
}

// column is the 1-based position after before, in UTF-16 units as the editor
// counts them.
func column(before []byte) int {
	n := 1
	for _, r := range string(before) {
		n += max(utf16.RuneLen(r), 1)
	}
	return n
}

// excerpt is the line, or the part of a long one around the match at.
func excerpt(line []byte, at int) string {
	start := 0
	if len(line) > maxHitText && at > maxHitText/4 {
		start = at - maxHitText/4
		for start < at && !utf8.RuneStart(line[start]) {
			start++
		}
	}
	end := min(len(line), start+maxHitText)
	for end < len(line) && end > start && !utf8.RuneStart(line[end]) {
		end--
	}
	return strings.ToValidUTF8(string(line[start:end]), "�")
}
