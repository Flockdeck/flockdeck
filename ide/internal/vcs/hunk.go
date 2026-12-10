package vcs

import (
	"context"
	"errors"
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

// ApplyHunk stages, unstages or reverts one hunk of a path's diff, as the
// client was shown it: a diff that has changed since is refused.
func ApplyHunk(ctx context.Context, dir string, p proto.HunkParams) error {
	side, args := Unstaged, []string{"apply", "--cached"}
	switch p.Action {
	case proto.HunkStage:
	case proto.HunkUnstage:
		side, args = Staged, []string{"apply", "--cached", "--reverse"}
	case proto.HunkRevert:
		// Writing the file runs any smudge filter, which only local config can name (a clone ships none), for an owner.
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
	prefix, err := repo(ctx, dir)
	if err != nil {
		return err
	}
	// git reads a patch's paths from the top of the repository; the diff
	// named them from the checkout.
	if prefix != "" {
		args = append(args, "--directory="+strings.TrimSuffix(prefix, "/"))
	}
	return gitFailed(gitx.WriteIndex(dir, patch, append(args, "--whitespace=nowarn", "-")...))
}
