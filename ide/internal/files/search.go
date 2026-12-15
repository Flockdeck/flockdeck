package files

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/diskfile"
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
	// The walk notes each checkout where its files go, and git lists them
	// all after, a few at once: starting git takes most of the time, and a
	// folder of 30 repositories took 30 runs of it one after another.
	type part struct {
		file     string // a file outside every checkout
		checkout string // or a checkout, by its path in dir
		inside   []string
		cut      bool
		failed   bool
	}
	var parts []*part
	loose := 0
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
				parts = append(parts, &part{checkout: filepath.ToSlash(rel)})
				return fs.SkipDir
			}
			return nil
		}
		if loose == limit {
			truncated = true
			return fs.SkipAll
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		parts = append(parts, &part{file: filepath.ToSlash(rel)})
		loose++
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	at := make(chan struct{}, listsAtOnce)
	var wg sync.WaitGroup
	for _, c := range parts {
		if c.checkout == "" {
			continue
		}
		wg.Add(1)
		at <- struct{}{}
		go func() {
			defer func() { <-at; wg.Done() }()
			var err error
			c.inside, c.cut, err = lsFiles(ctx, filepath.Join(dir, filepath.FromSlash(c.checkout)), limit)
			c.failed = err != nil // a repository git cannot list is left out
		}()
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	for _, c := range parts {
		switch {
		case c.checkout == "":
			c.inside = []string{c.file}
		case c.failed:
			continue
		default:
			for i, f := range c.inside {
				c.inside[i] = c.checkout + "/" + f
			}
		}
		if room := limit - len(paths); len(c.inside) > room {
			return append(paths, c.inside[:room]...), true, nil
		}
		paths = append(paths, c.inside...)
		if c.cut {
			return paths, true, nil
		}
	}
	return paths, truncated, nil
}

// listsAtOnce is how many checkouts of a folder git lists at once.
const listsAtOnce = 4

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
		// Lines are cut from data where they are, as bufio.ScanLines cuts
		// them, without copying each file into a scanner's buffer.
		for n, rest := 1, data; len(rest) > 0; n++ {
			var line []byte
			if i := bytes.IndexByte(rest, '\n'); i >= 0 {
				line, rest = rest[:i], rest[i+1:]
			} else {
				line, rest = rest, nil
			}
			line = bytes.TrimSuffix(line, []byte{'\r'})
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
//
// The next few files are read while each looks at one: reading 19,000 files
// one after another took 24 seconds on Windows, most of it waiting for each
// to open.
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
	type text struct {
		data []byte
		ok   bool
	}
	type next struct {
		p    string
		read chan text
	}
	queue := make(chan next, readAhead)
	done := make(chan struct{})
	var reads sync.WaitGroup
	defer reads.Wait() // before the root closes
	go func() {
		defer close(queue)
		folders := folderRoots{root: root}
		defer folders.close()
		for _, p := range paths {
			// The shield and the skips are asked here alone: neither is
			// safe to share.
			if hidden.hides(p) || skipped(skip, p) {
				continue
			}
			n := next{p, make(chan text, 1)}
			select {
			case queue <- n:
			case <-done:
				return
			}
			in, name, held := folders.of(p)
			reads.Add(1)
			go func() {
				defer reads.Done()
				defer held.Done()
				var t text
				if in != nil {
					t.data, t.ok = readText(in, name)
				}
				n.read <- t
			}()
		}
	}()
	defer func() {
		close(done)
		for range queue {
		}
	}()
	for n := range queue {
		if err := ctx.Err(); err != nil {
			return err
		}
		t := <-n.read
		if !t.ok {
			continue
		}
		if stop, err := each(n.p, t.data); stop || err != nil {
			return err
		}
	}
	return ctx.Err()
}

// readAhead is how many files a search reads ahead of the one it looks at.
const readAhead = 8

// folderRoots opens each folder of a search once, as a root of its own inside
// the checkout's, for the files in it. A root walks a path one folder at a
// time, opening each: a file nine folders down took ten opens to look at and
// ten more to read, 88% of a search of 100,000 files. The paths come sorted,
// so the files of a folder come together.
type folderRoots struct {
	root   *os.Root
	folder string
	in     *os.Root // the folder's, nil if it could not be opened
	users  *sync.WaitGroup
}

// of is the folder root of p, p's name in it, and what the reader of p marks
// done once it is finished with that root.
func (f *folderRoots) of(p string) (*os.Root, string, *sync.WaitGroup) {
	folder, name := path.Split(p)
	if f.users == nil || folder != f.folder {
		f.close()
		f.folder, f.users, f.in = folder, &sync.WaitGroup{}, f.root
		if folder != "" {
			sub, err := f.root.OpenRoot(filepath.FromSlash(strings.TrimSuffix(folder, "/")))
			if err != nil {
				sub = nil
			}
			f.in = sub
		}
	}
	f.users.Add(1)
	return f.in, filepath.FromSlash(name), f.users
}

// close lets go of the folder root once its readers are done with it.
func (f *folderRoots) close() {
	if f.users == nil || f.in == nil || f.in == f.root {
		return
	}
	in, users := f.in, f.users
	go func() {
		users.Wait()
		in.Close()
	}()
}

// readText is the contents of the regular text file name in root, or false
// for anything a search leaves out. What is opened is looked at again, without
// waiting on a FIFO, rather than asked about by name a second time.
func readText(root *os.Root, name string) ([]byte, bool) {
	// A file kept online only would be downloaded to be searched.
	full := filepath.Join(root.Name(), name)
	if fi, err := root.Lstat(name); err != nil || !diskfile.Regular(fi, full) || diskfile.OnlineOnly(fi) || fi.Size() > proto.MaxFileSize {
		return nil, false
	}
	f, err := root.OpenFile(name, os.O_RDONLY|openNoWait, 0)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !diskfile.Regular(fi, full) || fi.Size() > proto.MaxFileSize || isStateFile(f) {
		return nil, false
	}
	// Read into one buffer of the size the file says, and one byte more to
	// see that it did not grow past the limit.
	data := make([]byte, 0, fi.Size()+1)
	for {
		n, err := f.Read(data[len(data):cap(data)])
		data = data[:len(data)+n]
		if len(data) > proto.MaxFileSize {
			return nil, false
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, false
		}
		if len(data) == cap(data) {
			data = slices.Grow(data, 4096)
		}
	}
	if bytes.IndexByte(data[:min(len(data), 8000)], 0) >= 0 {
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
