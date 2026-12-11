package vcs

import (
	"context"
	"errors"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// Bisect finds the first commit with a fault by checking out commits between
// a bad and a good one for the person to test and mark. It is only ever
// marked by hand: bisect run, which runs a command, is never used, and the
// files git keeps for it (BISECT_LOG, BISECT_TERMS) are read to be shown,
// never replayed.

// maxBisectTerms is the most of BISECT_TERMS read.
const maxBisectTerms = 512

// bisecting says whether a bisect is under way in dir.
func bisecting(ctx context.Context, dir string) bool { return gitPathExists(ctx, dir, "BISECT_START") }

// BisectStart starts a bisect between bad (HEAD when empty) and good, and
// checks out the first commit to test.
func BisectStart(ctx context.Context, dir, bad, good string) (proto.BisectState, error) {
	var none proto.BisectState
	if err := startsOperation(ctx, dir); err != nil {
		return none, err
	}
	if bad == "" {
		bad = "HEAD"
	}
	ids := make([]string, 0, 2)
	for _, rev := range []string{bad, good} {
		if err := refArg(rev); err != nil {
			return none, err
		}
		// Resolved after --end-of-options, so git bisect sees only full ids.
		id, err := resolveCommit(ctx, dir, rev)
		if err != nil {
			return none, err
		}
		ids = append(ids, id)
	}
	if ids[0] == ids[1] {
		return none, coded(proto.CodeInvalid, "the good and the bad commit are the same")
	}
	// git would take a good commit that is not an ancestor and test merge bases.
	if _, err := gitx.ReadOnly(ctx, dir, "merge-base", "--is-ancestor", ids[1], ids[0]); err != nil {
		return none, coded(proto.CodeInvalid, "the good commit has to come before the bad one")
	}
	if err := gitFailed(gitx.WriteIndex(dir, "", "bisect", "start", ids[0], ids[1], "--")); err != nil {
		return none, err
	}
	return BisectStateOf(ctx, dir)
}

// BisectMarkCurrent marks the commit checked out, and git checks out the next.
func BisectMarkCurrent(ctx context.Context, dir string, mark proto.BisectMark) (proto.BisectState, error) {
	var none proto.BisectState
	if mark != proto.BisectGood && mark != proto.BisectBad && mark != proto.BisectSkip {
		return none, coded(proto.CodeInvalid, "a commit is marked good, bad or skip")
	}
	op, err := underWay(ctx, dir, "mark")
	if err != nil {
		return none, err
	}
	if op != proto.OperationBisect {
		return none, coded(proto.CodeConflict, "no bisect is under way")
	}
	st, err := BisectStateOf(ctx, dir)
	if err != nil {
		return none, err
	}
	if len(st.Terms) > 0 {
		return none, coded(proto.CodeConflict, "this bisect uses its own words for good and bad; mark it in a terminal")
	}
	if st.FirstBad != "" {
		return none, coded(proto.CodeConflict, "the bisect has found the first bad commit; end it")
	}
	if err := gitFailed(gitx.WriteIndex(dir, "", "bisect", string(mark))); err != nil {
		return none, err
	}
	return BisectStateOf(ctx, dir)
}

// BisectStateOf reads the bisect under way from git's refs for it.
func BisectStateOf(ctx context.Context, dir string) (proto.BisectState, error) {
	st := proto.BisectState{Good: []string{}, Skipped: []string{}}
	if _, err := repo(ctx, dir); err != nil {
		return st, err
	}
	if !bisecting(ctx, dir) {
		return st, nil
	}
	st.Active = true
	if head, err := resolveCommit(ctx, dir, "HEAD"); err == nil {
		st.Current = head
	}
	terms, err := bisectTerms(ctx, dir)
	if err != nil {
		return st, err
	}
	if terms != nil {
		st.Terms = terms
	}
	out, err := gitx.ReadOnlyCapped(ctx, dir, maxStatus, "for-each-ref", "--format=%(refname)%00%(objectname)", "refs/bisect/")
	if err != nil {
		return st, gitFailed(err)
	}
	badRef, goodRef := "refs/bisect/bad", "refs/bisect/good-"
	if terms != nil {
		badRef, goodRef = "refs/bisect/"+terms[0], "refs/bisect/"+terms[1]+"-"
	}
	for line := range strings.SplitSeq(strings.TrimSpace(out), "\n") {
		name, id, ok := strings.Cut(line, "\x00")
		if !ok || !commitID.MatchString(id) {
			continue
		}
		switch {
		case name == badRef:
			st.Bad = id
		case strings.HasPrefix(name, goodRef):
			st.Good = append(st.Good, id)
		case strings.HasPrefix(name, "refs/bisect/skip-"):
			st.Skipped = append(st.Skipped, id)
		}
	}
	if st.Bad == "" || len(st.Good) == 0 {
		return st, nil
	}
	// The commits still in question: under the bad one, not under a good one.
	args := []string{"rev-list", st.Bad}
	for _, g := range st.Good {
		args = append(args, "^"+g)
	}
	list, err := gitx.ReadOnlyCapped(ctx, dir, maxLogRead, append(args, "--")...)
	if err != nil {
		return st, gitFailed(err)
	}
	left := strings.Fields(list)
	st.Remaining = len(slices.DeleteFunc(slices.Clone(left), func(id string) bool { return slices.Contains(st.Skipped, id) }))
	if len(left) == 1 {
		st.FirstBad = st.Bad
	}
	return st, nil
}

// bisectStartPoint is where a bisect goes back to when it ends: the branch
// or commit in BISECT_START, a file anything that writes .git can change, so
// it is checked as a branch that exists or resolved to a full commit id, and
// never handed to git as it is.
func bisectStartPoint(ctx context.Context, dir string) (string, error) {
	bad := coded(proto.CodeConflict, "the bisect's start point is not a branch or commit; end it in a terminal")
	text, err := readGitFile(ctx, dir, "BISECT_START", maxBisectTerms)
	if err != nil {
		return "", bad
	}
	text = strings.TrimSpace(text)
	if checkRefName(ctx, dir, "refs/heads/", text, "") == nil {
		if _, err := gitx.ReadOnly(ctx, dir, "rev-parse", "--verify", "--quiet", "--end-of-options", "refs/heads/"+text); err == nil {
			return text, nil
		}
	}
	if refArg(text) != nil {
		return "", bad
	}
	id, err := resolveCommit(ctx, dir, text)
	if err != nil {
		return "", bad
	}
	return id, nil
}

// readGitFile reads at most max bytes of a file git keeps for dir.
func readGitFile(ctx context.Context, dir, name string, max int) (string, error) {
	path, err := gitPath(ctx, dir, name)
	if err != nil {
		return "", err
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	buf := make([]byte, max)
	n, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return "", err
	}
	return string(buf[:n]), nil
}

// bisectTerms is the words a bisect uses for bad and good when they are not
// those, from BISECT_TERMS, which only git and the person write; nil for
// the usual ones.
func bisectTerms(ctx context.Context, dir string) ([]string, error) {
	text, err := readGitFile(ctx, dir, "BISECT_TERMS", maxBisectTerms)
	if err != nil {
		return nil, nil
	}
	lines := strings.Fields(text)
	if len(lines) < 2 || (lines[0] == "bad" && lines[1] == "good") {
		return nil, nil
	}
	// Each must be a ref name part to name a ref, and is shown escaped.
	terms := lines[:2]
	for _, t := range terms {
		if err := checkRefName(ctx, dir, "refs/bisect/", t, "the bisect's terms are not ones git takes"); err != nil {
			return nil, err
		}
	}
	return terms, nil
}
