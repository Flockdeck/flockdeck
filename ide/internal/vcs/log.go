package vcs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

const (
	// maxLogRead is the most log read for one page.
	maxLogRead = 4 << 20
	// maxCommitFiles is the most changed files a commit lists.
	maxCommitFiles = 2000
)

// commitLayout is how a log is written for parse to read: each record
// starts with record and its fields are split by field. With body, the whole
// message comes last.
//
// A name, a subject and a message are other people's text and may hold any
// byte but NUL, the control characters once used as separators included: a
// subject with them in made up commits of its own in a log, and threw out its
// paging. So each separator ends in a value nobody can know in advance.
type commitLayout struct{ record, field string }

func newCommitLayout() commitLayout {
	nonce := make([]byte, 12)
	_, _ = rand.Read(nonce) // never fails
	n := hex.EncodeToString(nonce)
	return commitLayout{record: "\x1e" + n + "\x1e", field: "\x1f" + n + "\x1f"}
}

func (l commitLayout) format(body bool) string {
	f := "--format=" + l.record + "%H" + l.field + "%P" + l.field + "%an" + l.field + "%ae" + l.field + "%aI" + l.field + "%s"
	if body {
		f += l.field + "%B"
	}
	return f
}

// logArgs go ahead of every log: no colour, no signature checks, no
// decorations the format does not ask for.
var logArgs = []string{"--no-optional-locks", "log", "--no-color", "--no-show-signature"}

// commitID is a whole or abbreviated commit id.
var commitID = regexp.MustCompile(`^[0-9a-f]{4,64}$`)

// refName is what Log takes as a ref: a branch, tag or commit id. Revision
// syntax (ranges, ^, ~, @{}) is not a ref.
var refName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._/-]*$`)

// checkRev refuses what is not a refName.
func checkRev(ref string) error {
	if !refName.MatchString(ref) || strings.Contains(ref, "..") {
		return coded(proto.CodeInvalid, "not a branch or commit: "+ref)
	}
	return nil
}

// parse reads a log written with l.format. The body, when asked for, is
// returned beside each commit.
func (l commitLayout) parse(out string, body bool) ([]proto.CommitInfo, []string) {
	commits := []proto.CommitInfo{}
	var bodies []string
	want := 6
	if body {
		want = 7
	}
	for rec := range strings.SplitSeq(out, l.record) {
		f := strings.SplitN(rec, l.field, want)
		if len(f) != want {
			continue
		}
		parents := strings.Fields(f[1])
		if parents == nil {
			parents = []string{}
		}
		commits = append(commits, proto.CommitInfo{
			ID: strings.TrimSpace(f[0]), Parents: parents, Author: f[2], Email: f[3], Date: f[4],
			Subject: strings.TrimRight(f[5], "\r\n"),
		})
		if body {
			bodies = append(bodies, strings.TrimRight(f[6], "\r\n"))
		}
	}
	return commits, bodies
}

// resolveCommit is the full id of the commit rev names. A rev that names no
// commit is not found.
func resolveCommit(ctx context.Context, dir, rev string) (string, error) {
	if what := namesTwo(ctx, dir, rev); what != "" {
		return "", coded(proto.CodeConflict, rev+" names "+what+"; pick it from a list, or name it in full")
	}
	out, err := gitx.ReadOnly(ctx, dir, "rev-parse", "--verify", "--quiet", "--end-of-options", rev+"^{commit}")
	id := strings.TrimSpace(out)
	if err != nil || !commitID.MatchString(id) {
		return "", coded(proto.CodeNotFound, "no commit called "+rev)
	}
	return id, nil
}

// namesTwo says what two things rev could name, or "" when it names at most
// one. git picks between them by its own order, a tag before a branch and a
// branch before a commit whose id starts with rev, so anything that can make
// a ref, an agent included, could make a name the window sends lead
// elsewhere: a branch named like a commit's short id, a tag named like a
// branch. A full id, HEAD, a refs/ name and anything with git's revision
// syntax name one thing and are not asked about.
func namesTwo(ctx context.Context, dir, rev string) string {
	if rev == "HEAD" || fullID.MatchString(rev) || strings.HasPrefix(rev, "refs/") || strings.ContainsAny(rev, "^~:@{}") {
		return ""
	}
	// The refs git tries for a bare name, in its order.
	candidates := []string{"refs/" + rev, "refs/tags/" + rev, "refs/heads/" + rev, "refs/remotes/" + rev, "refs/remotes/" + rev + "/HEAD"}
	out, err := gitx.ReadOnly(ctx, dir, append([]string{"for-each-ref", "--format=%(refname)"}, candidates...)...)
	if err != nil {
		return ""
	}
	var found []string
	for _, ref := range outputLines(out) {
		if slices.Contains(candidates, ref) {
			found = append(found, ref)
		}
	}
	if shortID.MatchString(rev) {
		// Any object at all whose id starts with rev, which git would take
		// were there no ref of that name.
		if objs, err := gitx.ReadOnly(ctx, dir, "rev-parse", "--disambiguate="+rev); err == nil && strings.TrimSpace(objs) != "" {
			found = append(found, "a commit")
		}
	}
	if len(found) < 2 {
		return ""
	}
	return strings.Join(found[:2], " and ")
}

// shortID is a hex string git could read as the start of an object id.
var shortID = regexp.MustCompile(`^[0-9a-f]{4,63}$`)

// cursor is where a page of a log starts: the tip the first page was read
// from, so that new commits do not shift the pages, and how many commits of
// it came before.
type cursor struct {
	tip  string
	skip int
}

// maxLogSkip is the furthest into a history a cursor may start: far past any
// page a person scrolls to, and short of a walk of a huge history per call.
const maxLogSkip = 1_000_000

func (c cursor) String() string { return c.tip + ":" + strconv.Itoa(c.skip) }

func parseCursor(s string) (cursor, error) {
	tip, n, ok := strings.Cut(s, ":")
	skip, err := strconv.Atoi(n)
	if !ok || err != nil || skip < 0 || skip > maxLogSkip || !commitID.MatchString(tip) {
		return cursor{}, coded(proto.CodeInvalid, "not a log cursor: "+s)
	}
	return cursor{tip, skip}, nil
}

// Log is a page of the commits of p.Ref, or of HEAD, newest first. With p.Path
// it is the commits that changed that path, followed through renames. In a
// checkout that is a subfolder of its repository, only commits that changed
// something under it are listed.
func Log(ctx context.Context, dir string, p proto.LogParams) (proto.LogResult, error) {
	res := proto.LogResult{Commits: []proto.CommitInfo{}}
	limit := p.Limit
	switch {
	case limit == 0:
		limit = proto.DefaultLogLimit
	case limit < 0 || limit > proto.MaxLogLimit:
		return res, coded(proto.CodeInvalid, "a log page holds 1 to "+strconv.Itoa(proto.MaxLogLimit)+" commits")
	}
	if p.Path != "" {
		if err := visible(dir, p.Path); err != nil {
			return res, err
		}
	}
	filters, err := logFilters(p.Author, p.Text)
	if err != nil {
		return res, err
	}
	if p.Ref != "" {
		if err := checkRev(p.Ref); err != nil {
			return res, err
		}
	}
	prefix, err := repo(ctx, dir)
	if err != nil {
		return res, err
	}
	var at cursor
	if p.Cursor != "" {
		if at, err = parseCursor(p.Cursor); err != nil {
			return res, err
		}
	} else {
		ref := p.Ref
		if ref == "" {
			ref = "HEAD"
		}
		if at.tip, err = resolveCommit(ctx, dir, ref); err != nil {
			if p.Ref == "" {
				return res, nil // nothing committed yet
			}
			return res, err
		}
	}
	layout := newCommitLayout()
	args := append(append([]string(nil), logArgs...), layout.format(false), "--skip="+strconv.Itoa(at.skip), "-n", strconv.Itoa(limit+1))
	args = append(args, filters...)
	switch {
	// git follows one file through renames, never a folder.
	case p.Path != "" && isFolder(dir, p.Path):
		args = append(args, at.tip, "--", literal(p.Path))
	case p.Path != "":
		args = append(args, "--follow", at.tip, "--", literal(p.Path))
	case prefix != "":
		args = append(args, at.tip, "--", ".")
	default:
		args = append(args, at.tip, "--")
	}
	out, err := gitx.ReadOnlyCapped(ctx, dir, maxLogRead, args...)
	if errors.Is(err, gitx.ErrTooLarge) {
		return res, coded(proto.CodeTooLarge, "this page of the log is too large; ask for fewer commits")
	}
	if err != nil {
		return res, gitFailed(err)
	}
	res.Commits, _ = layout.parse(out, false)
	if len(res.Commits) > limit {
		res.Commits = res.Commits[:limit]
		res.Next = cursor{at.tip, at.skip + limit}.String()
	}
	return res, nil
}

// logFilters are the arguments that keep a log to commits by author, or with
// text in their message: each one argument, so no value is read as an
// option, and plain text in any case. A filter longer than MaxLogFilter, or
// with a NUL or a line break, is refused.
func logFilters(author, text string) ([]string, error) {
	var args []string
	for _, f := range []struct{ flag, value string }{{"--author=", author}, {"--grep=", text}} {
		if f.value == "" {
			continue
		}
		if len(f.value) > proto.MaxLogFilter || strings.ContainsAny(f.value, "\x00\r\n") {
			return nil, coded(proto.CodeInvalid, "a log filter is one line of at most "+strconv.Itoa(proto.MaxLogFilter)+" bytes")
		}
		args = append(args, f.flag+f.value)
	}
	if args != nil {
		args = append(args, "--fixed-strings", "--regexp-ignore-case")
	}
	return args, nil
}

// isFolder reports whether path is a folder of the checkout now.
func isFolder(dir, path string) bool {
	_, err := files.Folder(dir, path)
	return err == nil
}

// visible refuses a path that is not a path inside the checkout, or one that
// the checkout's listings hide.
func visible(dir, path string) error {
	if err := checkPath(path); err != nil {
		return err
	}
	if files.Shielded(dir)(path) {
		return coded(proto.CodeNotFound, "not a path inside the checkout: "+path)
	}
	return notStateFile(dir, path)
}

// notStateFile refuses the file at path when it is one of Flockdeck's own
// files under a second name: a hard link, which no check of paths sees.
func notStateFile(dir, path string) error {
	if files.LinksToState(filepath.Join(dir, filepath.FromSlash(path))) {
		return coded(proto.CodeForbidden, path+" is one of Flockdeck's own files, so it cannot be shown here")
	}
	return nil
}

// Show is a commit's message and the files it changed from its first parent,
// under the checkout.
func Show(ctx context.Context, dir, rev string) (proto.CommitDetail, error) {
	var res proto.CommitDetail
	if !commitID.MatchString(rev) {
		return res, coded(proto.CodeInvalid, "not a commit id: "+rev)
	}
	if _, err := repo(ctx, dir); err != nil {
		return res, err
	}
	id, err := resolveCommit(ctx, dir, rev)
	if err != nil {
		return res, err
	}
	if res.CommitInfo, res.Body, err = commitWithMessage(ctx, dir, id); err != nil {
		return res, err
	}
	res.Files, res.Truncated, err = changedBetween(ctx, dir, parentOf(ctx, dir, res.CommitInfo), res.ID)
	return res, err
}

// commitWithMessage is the commit of a full id, with its whole message.
func commitWithMessage(ctx context.Context, dir, id string) (proto.CommitInfo, string, error) {
	layout := newCommitLayout()
	out, err := gitx.ReadOnlyCapped(ctx, dir, maxLogRead, append(append([]string(nil), logArgs...), layout.format(true), "-n", "1", id, "--")...)
	if err != nil {
		return proto.CommitInfo{}, "", gitFailed(err)
	}
	commits, bodies := layout.parse(out, true)
	if len(commits) != 1 {
		return proto.CommitInfo{}, "", coded(proto.CodeNotFound, "no commit called "+id)
	}
	return commits[0], bodies[0], nil
}

// parentOf is what a commit is compared with: its first parent, or the empty
// tree for a first commit.
func parentOf(ctx context.Context, dir string, c proto.CommitInfo) string {
	if len(c.Parents) == 0 {
		return emptyTree(ctx, dir)
	}
	return c.Parents[0]
}

// changedBetween lists the files under the checkout that differ between two
// commits, or with one, between it and the working tree, without the ones
// the checkout's listings hide. The commits are full ids.
func changedBetween(ctx context.Context, dir string, ids ...string) ([]proto.CommitFile, bool, error) {
	command := diffCommits // reads no working tree: with two ids, switched below for one
	if len(ids) == 1 {
		command = diffWorktree
	}
	read := func(format string) (string, bool, error) {
		args := slices.Concat([]string{"--no-optional-locks", command}, viewFlags, []string{format, "-z"}, ids, []string{"--"})
		out, err := gitx.ReadOnlyCapped(ctx, dir, maxLogRead, args...)
		cut := errors.Is(err, gitx.ErrTooLarge)
		if err != nil && !cut {
			return "", false, gitFailed(err)
		}
		return out, cut, nil
	}
	out, cut, err := read("--name-status")
	if err != nil {
		return nil, false, err
	}
	list := parseNameStatus(out)
	if command == diffWorktree {
		// diff-index names a file whose stat data is stale as changed; its
		// counts compare content, and leave such a file out.
		counts, countsCut, err := read("--numstat")
		if err != nil {
			return nil, false, err
		}
		if !countsCut {
			changed := map[string]bool{}
			for _, p := range numstatPaths(counts) {
				changed[p] = true
			}
			list = slices.DeleteFunc(list, func(f proto.CommitFile) bool { return !changed[f.Path] })
		}
	}
	hidden := files.Shielded(dir)
	kept := []proto.CommitFile{}
	for _, f := range list {
		if hidden(f.Path) {
			continue
		}
		if f.From != "" && hidden(f.From) {
			f.From = ""
		}
		if len(kept) == maxCommitFiles {
			return kept, true, nil
		}
		kept = append(kept, f)
	}
	return kept, cut, nil
}

// parseNameStatus reads `git diff --name-status -z`: a status, then one path,
// or two for a rename or copy.
func parseNameStatus(out string) []proto.CommitFile {
	var list []proto.CommitFile
	f := strings.Split(out, "\x00")
	for i := 0; i+1 < len(f); i++ {
		st := f[i]
		if st == "" {
			continue
		}
		c := proto.CommitFile{Status: st[:1], Path: f[i+1]}
		i++
		if (c.Status == "R" || c.Status == "C") && i+1 < len(f) {
			c.From, c.Path = c.Path, f[i+1]
			i++
		}
		list = append(list, c)
	}
	return list
}

// CommitDiff is what a commit changed in one path, from its first parent. A
// renamed path is shown as the rename.
func CommitDiff(ctx context.Context, dir, rev, path string) (proto.DiffResult, error) {
	var res proto.DiffResult
	if err := visible(dir, path); err != nil {
		return res, err
	}
	d, err := Show(ctx, dir, rev)
	if err != nil {
		return res, err
	}
	var from string
	found := false
	for _, f := range d.Files {
		if f.Path == path {
			from, found = f.From, true
			break
		}
	}
	if !found {
		return res, nil
	}
	// reads no working tree: a commit and its parent.
	args := patchArgs(diffCommits, parentOf(ctx, dir, d.CommitInfo), d.ID, "--", literal(path))
	if from != "" {
		args = append(args, literal(from))
	}
	return readDiff(ctx, dir, args)
}

// LastCommitOf is the checkout's last commit, with its whole message, and the
// remote-tracking branches that already have it.
func LastCommitOf(ctx context.Context, dir string) (proto.LastCommit, error) {
	res := proto.LastCommit{Pushed: []string{}}
	if _, err := repo(ctx, dir); err != nil {
		return res, err
	}
	// The commit is read by HEAD, and its id comes with it. Only when that
	// fails is HEAD asked about, to say whether anything is committed.
	var err error
	if res.CommitInfo, res.Message, err = commitWithMessage(ctx, dir, "HEAD"); err != nil {
		if _, none := resolveCommit(ctx, dir, "HEAD"); none != nil {
			return res, coded(proto.CodeNotFound, "nothing is committed yet")
		}
		return res, err
	}
	out, err := gitx.ReadOnlyCapped(ctx, dir, maxLogRead, "for-each-ref", "--contains", res.ID, "--format=%(refname)", "refs/remotes")
	if err != nil && !errors.Is(err, gitx.ErrTooLarge) {
		return res, gitFailed(err)
	}
	for name := range strings.SplitSeq(out, "\n") {
		name = strings.TrimPrefix(strings.TrimSpace(name), "refs/remotes/")
		// origin/HEAD only points at another of them.
		if name == "" || strings.HasSuffix(name, "/HEAD") {
			continue
		}
		if len(res.Pushed) == proto.MaxPushedBranches {
			break
		}
		res.Pushed = append(res.Pushed, name)
	}
	return res, nil
}
