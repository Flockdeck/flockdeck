package vcs

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// hunkPatch is a patch of one hunk of a one-file diff: the file's heading and
// the hunk at index n, counting "@@" headings from 0. It is false when the diff
// has no such hunk.
func hunkPatch(diff string, n int) (string, bool) {
	lines := strings.SplitAfter(diff, "\n")
	var head strings.Builder
	i := 0
	for ; i < len(lines) && !strings.HasPrefix(lines[i], "@@"); i++ {
		if strings.HasPrefix(lines[i], "Binary files ") || i > 0 && strings.HasPrefix(lines[i], "diff ") {
			return "", false
		}
		head.WriteString(lines[i])
	}
	if !strings.HasPrefix(head.String(), "diff --git ") {
		return "", false
	}
	for hunk := 0; i < len(lines); hunk++ {
		end := i + 1
		for end < len(lines) && !strings.HasPrefix(lines[end], "@@") && !strings.HasPrefix(lines[end], "diff ") {
			end++
		}
		if hunk == n {
			body := strings.Join(lines[i:end], "")
			if !strings.HasSuffix(body, "\n") {
				body += "\n"
			}
			return head.String() + body, true
		}
		if end < len(lines) && strings.HasPrefix(lines[end], "diff ") {
			break
		}
		i = end
	}
	return "", false
}

// diffRow is one line of a hunk's body, with its "No newline" marker if it has
// one, and its number on its side.
type diffRow struct {
	text, marker string
	at           proto.DiffLine
}

// pickLines keeps of a one-hunk patch only the added and removed lines picked,
// for a patch applied forward (stage) or in reverse (unstage, revert). A line
// not picked stays as it is: one that is there before the patch is applied
// becomes context, and one that is not is left out. Within a run of changes
// the removed and added lines are paired in order, as the side-by-side diff
// shows them, so that a line kept as context stays in its row. git apply is
// told to count the hunk's lines again.
func pickLines(patch string, picked []proto.DiffLine, reverse bool) (string, error) {
	lines := strings.SplitAfter(patch, "\n")
	at := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, "@@") })
	var old, now int
	if at < 0 || !hunkStarts(lines[at], &old, &now) {
		return "", coded(proto.CodeInvalid, "the hunk heading cannot be read")
	}
	var out strings.Builder
	for _, l := range lines[:at+1] {
		out.WriteString(l)
	}
	if len(picked) > len(lines) {
		return "", coded(proto.CodeInvalid, "more lines are picked than the hunk has")
	}
	want := make(map[proto.DiffLine]bool, len(picked))
	for _, l := range picked {
		want[l] = true
	}
	found := 0
	// emit writes one line as kept, as context, or not at all.
	emit := func(r diffRow, sign byte) {
		if want[r.at] {
			found++
			out.WriteString(r.text + r.marker)
			return
		}
		// What the patch starts from is the old side going forward and the
		// new side in reverse; a line there that is not picked stays.
		if (sign == '-') != reverse {
			out.WriteString(" " + r.text[1:] + r.marker)
		}
	}
	var removed, added []diffRow
	flush := func() {
		for i := range max(len(removed), len(added)) {
			if i < len(removed) {
				emit(removed[i], '-')
			}
			if i < len(added) {
				emit(added[i], '+')
			}
		}
		removed, added = nil, nil
	}
	var last *diffRow
	for _, l := range lines[at+1:] {
		if l == "" {
			continue
		}
		switch l[0] {
		case '-':
			removed = append(removed, diffRow{text: l, at: proto.DiffLine{Side: proto.SideOld, Line: old}})
			last = &removed[len(removed)-1]
			old++
		case '+':
			added = append(added, diffRow{text: l, at: proto.DiffLine{Side: proto.SideNew, Line: now}})
			last = &added[len(added)-1]
			now++
		case '\\':
			// "No newline at end of file" goes with the line before it.
			if last != nil {
				last.marker = l
			} else {
				out.WriteString(l)
			}
		default:
			flush()
			out.WriteString(l)
			last = nil
			old++
			now++
		}
	}
	flush()
	if found != len(picked) {
		return "", coded(proto.CodeInvalid, "a line picked is not an added or removed line of the hunk")
	}
	return out.String(), nil
}

// hunkStarts reads the first old and new line numbers of a "@@" heading.
func hunkStarts(heading string, old, now *int) bool {
	i := strings.Index(heading, " +")
	if i < 0 {
		return false
	}
	_, err1 := fmt.Sscanf(heading, "@@ -%d", old)
	_, err2 := fmt.Sscanf(heading[i:], " +%d", now)
	return err1 == nil && err2 == nil
}

// ApplyHunk stages, unstages or reverts one hunk of a path's diff, as the
// client was shown it: a diff that has changed since is refused.
func ApplyHunk(ctx context.Context, dir string, p proto.HunkParams) error {
	side, args := Unstaged, []string{"apply", "--cached"}
	switch p.Action {
	case proto.HunkStage:
	case proto.HunkUnstage:
		side, args = Staged, []string{"apply", "--cached", "--reverse"}
	case proto.HunkRevert:
		// Only this one writes the file, and with it any smudge filter.
		if _, err := writesFiles(ctx, dir); err != nil {
			return err
		}
		args = []string{"apply", "--reverse"}
	default:
		return coded(proto.CodeInvalid, "not a hunk action: "+string(p.Action))
	}
	if err := checkPath(p.Path); err != nil {
		return err
	}
	st, err := Status(ctx, "", dir)
	if err != nil {
		return err
	}
	c, ok := find(st.Changes, p.Path)
	switch {
	case !ok:
		return coded(proto.CodeConflict, p.Path+" has no changes any more")
	case c.Conflict:
		return coded(proto.CodeConflict, p.Path+" has an unresolved merge conflict; resolve it first")
	case c.Index == "?":
		return coded(proto.CodeInvalid, p.Path+" is not in git yet: stage or delete the whole file")
	case side == Staged && c.From != "":
		return coded(proto.CodeInvalid, p.Path+" is a staged rename: unstage the whole file")
	}
	text, err := diffText(ctx, dir, p.Path, side)
	if errors.Is(err, gitx.ErrTooLarge) {
		return coded(proto.CodeTooLarge, "the diff of "+p.Path+" is too large to take apart")
	}
	if err != nil {
		return err
	}
	if diffVersion(text) != p.Version {
		return coded(proto.CodeConflict, p.Path+" changed since its diff was shown. Look at the diff again.")
	}
	patch, ok := hunkPatch(text, p.Hunk)
	if !ok {
		return coded(proto.CodeInvalid, "the diff of "+p.Path+" has no such hunk")
	}
	if len(p.Lines) > 0 {
		if patch, err = pickLines(patch, p.Lines, p.Action != proto.HunkStage); err != nil {
			return err
		}
		args = append(args, "--recount")
	}
	prefix, err := repo(ctx, dir)
	if err != nil {
		return err
	}
	// git reads a patch's paths from the top of the repository; the diff
	// named them from the checkout.
	if prefix != "" {
		args = append(args, "--directory="+strings.TrimSuffix(prefix, "/"))
	}
	return applyChanging(ctx, dir, p.Path, patch, append(args, "--whitespace=nowarn", "-")...)
}

// applyChanging runs git apply with args on patch in dir, and fails unless the
// file at rel, or its entry in the index, changed: git exits 0 for a patch
// whose paths it passed over, as it does those outside the folder it runs in.
func applyChanging(ctx context.Context, dir, rel, patch string, args ...string) error {
	before, err := fileState(ctx, dir, rel)
	if err != nil {
		return err
	}
	if err := gitx.WriteIndex(dir, patch, args...); err != nil {
		return gitFailed(err)
	}
	after, err := fileState(ctx, dir, rel)
	if err != nil {
		return err
	}
	if after == before {
		return coded(proto.CodeConflict, "git changed nothing in "+rel+". Look at the diff again.")
	}
	return nil
}

// fileState is what the file at rel holds and its entry in the index, to tell
// whether a command changed either.
// The file is hashed as it is read (see fileHash), so one of any size takes
// little memory.
func fileState(ctx context.Context, dir, rel string) (string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	sum, err := fileHash(root, filepath.FromSlash(rel))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	entry, err := gitx.ReadOnly(ctx, dir, "ls-files", "--stage", "--", literal(rel))
	if err != nil {
		return "", gitFailed(err)
	}
	return sum + " " + entry, nil
}

// UndoHunk takes one hunk of a branch's committed work back out of the file in
// its checkout, as a change the agent working there sees in git status: what
// reviewing an agent's branch rejects. It is refused unless the checkout is
// still at the commit whose diff was shown and the hunk is still the one
// shown, and while the file has a change of its own, which the undo would mix
// with. The hunk must come out cleanly, asked of git before the file is
// written.
func UndoHunk(ctx context.Context, dir string, p proto.UndoHunkParams) error {
	if err := checkPath(p.Path); err != nil {
		return err
	}
	// The branch diff names files from the top of the repository, as git
	// apply reads them; the checks name them from the checkout.
	prefix, err := repo(ctx, dir)
	if err != nil {
		return err
	}
	rel, inside := strings.CutPrefix(p.Path, prefix)
	if !inside {
		return coded(proto.CodeInvalid, p.Path+" is outside the checkout")
	}
	if err := visible(dir, rel); err != nil {
		return err
	}
	// In full: a short id could be read as a branch of that name.
	if !fullCommitID.MatchString(p.Into) || !fullCommitID.MatchString(p.Commit) {
		return coded(proto.CodeInvalid, "name the commits by their full ids")
	}
	if _, err := startsOperation(ctx, dir); err != nil {
		return err
	}
	again := coded(proto.CodeConflict, p.Path+" changed since its diff was shown. Look at the diff again.")
	head, err := line(ctx, dir, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return err
	}
	if head != p.Commit {
		return again
	}
	st, err := Status(ctx, "", dir)
	if err != nil {
		return err
	}
	if _, ok := find(st.Changes, rel); ok {
		return coded(proto.CodeConflict, p.Path+" has changes that are not committed; commit or revert them first")
	}
	span := p.Into + "..." + head
	// A renamed file's diff pairs it with its old name, as the preview shows
	// it, so both are asked for.
	paths, err := withOldName(ctx, dir, span, p.Path)
	if err != nil {
		return err
	}
	text, cut, err := branchDiff(ctx, dir, span, proto.MaxPatch, paths...)
	if err != nil {
		return err
	}
	if cut {
		return coded(proto.CodeTooLarge, "the diff of "+p.Path+" is too large to take apart")
	}
	patch, ok := hunkPatch(text, p.Hunk)
	if !ok || hunkBody(patch) != p.Lines {
		return again
	}
	// Reversed, a rename's patch would move the file back too: only the
	// lines are undone, in the file at its new name.
	if patch, ok = atNewName(patch); !ok {
		return again
	}
	if err := noLinkOrModule(ctx, dir, patch); err != nil {
		return err
	}
	if err := gitx.WriteIndex(dir, patch, "apply", "--reverse", "--check", "--whitespace=nowarn"); err != nil {
		return coded(proto.CodeConflict, "that change does not come out of "+p.Path+" cleanly: "+gitx.ErrorOutput(err))
	}
	return applyChanging(ctx, dir, rel, patch, "apply", "--reverse", "--whitespace=nowarn")
}

// fullCommitID is a whole SHA-1 or SHA-256 commit id, which git reads as an
// object before any ref of the same name.
var fullCommitID = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

// hunkBody is the lines of a one-hunk patch after its "@@" heading, without
// git's "\\ No newline" notes: what the window shows of the hunk.
func hunkBody(patch string) string {
	_, body, _ := strings.Cut(patch, "\n@@")
	_, body, _ = strings.Cut(body, "\n")
	var keep []string
	for l := range strings.SplitSeq(strings.TrimSuffix(body, "\n"), "\n") {
		if !strings.HasPrefix(l, "\\") {
			keep = append(keep, strings.TrimSuffix(l, "\r"))
		}
	}
	return strings.Join(keep, "\n")
}

// withOldName is path, and the name it had before span if span renamed or
// copied it there, found as branchDiff finds renames.
func withOldName(ctx context.Context, dir, span, path string) ([]string, error) {
	// reads no working tree: span is a range of commits.
	args := append(append([]string{}, branchDiffArgs...), "--name-status", "-z", span, "--")
	out, err := gitx.ReadOnlyCapped(ctx, dir, maxLogRead, args...)
	if err != nil && !errors.Is(err, gitx.ErrTooLarge) {
		return nil, gitFailed(err)
	}
	for _, f := range parseNameStatus(out) {
		if f.Path == path && f.From != "" {
			return []string{f.From, path}, nil
		}
	}
	return []string{path}, nil
}

// atNewName is a one-file patch with a rename's or copy's heading made a
// change to the file at its new name: git's own "+++" name for both sides,
// with the rename, copy, similarity and index lines left out. Any other
// patch is as it was. It is false when the heading has no "+++" line.
func atNewName(patch string) (string, bool) {
	head, rest, ok := strings.Cut(patch, "\n@@")
	if !ok {
		return "", false
	}
	if !strings.Contains(head, "\nrename from ") && !strings.Contains(head, "\ncopy from ") {
		return patch, true
	}
	var plus string
	for l := range strings.SplitSeq(head, "\n") {
		if strings.HasPrefix(l, "+++ ") {
			plus = l
		}
	}
	name := strings.TrimPrefix(plus, "+++ ")
	if plus == "" || !strings.Contains(name, "b/") {
		return "", false
	}
	old := strings.Replace(name, "b/", "a/", 1)
	return "diff --git " + old + " " + name + "\n--- " + old + "\n" + plus + "\n@@" + rest, true
}
