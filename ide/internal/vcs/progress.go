package vcs

// How far a rebase, or a cherry-pick or revert of several commits, has got
// when it stops, and skipping the commit it stopped at.

import (
	"context"
	"strconv"
	"strings"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// maxProgressFile is the most of git's small state files read for progress.
const maxProgressFile = 4 << 10

// progress is where the operation under way in dir has got, or nil when git
// does not say.
func progress(ctx context.Context, dir string, op proto.Operation) *proto.OperationProgress {
	small := func(name string) string {
		text, err := readGitFile(ctx, dir, name, maxProgressFile)
		if err != nil {
			return ""
		}
		return strings.TrimSpace(text)
	}
	var p proto.OperationProgress
	switch op {
	case proto.OperationRebase:
		p.Step, _ = strconv.Atoi(small("rebase-merge/msgnum"))
		p.Total, _ = strconv.Atoi(small("rebase-merge/end"))
		p.Commit = small("rebase-merge/stopped-sha")
		if p.Commit == "" {
			// The one it stopped at is the last done.
			if done, err := readGitFile(ctx, dir, "rebase-merge/done", maxSequencerFile); err == nil {
				if l := outputLines(done); len(l) > 0 {
					if f := strings.Fields(l[len(l)-1]); len(f) > 1 {
						p.Commit = f[1]
					}
				}
			}
		}
		if p.Total > 0 {
			p.Left = max(0, p.Total-p.Step)
		}
	case proto.OperationCherryPick, proto.OperationRevert:
		head := map[proto.Operation]string{proto.OperationCherryPick: "CHERRY_PICK_HEAD", proto.OperationRevert: "REVERT_HEAD"}[op]
		p.Commit, _ = line(ctx, dir, "rev-parse", "-q", "--verify", head)
		// The todo list holds the one it stopped at, then the rest.
		if todo, err := readGitFile(ctx, dir, "sequencer/todo", maxSequencerFile); err == nil {
			for _, l := range outputLines(todo) {
				if f := strings.Fields(l); len(f) > 1 && !strings.HasPrefix(f[0], "#") && (p.Commit == "" || !strings.HasPrefix(p.Commit, f[1])) {
					p.Left++
				}
			}
		}
	default:
		return nil
	}
	// The files are git's, and anything that writes .git writes them: only an
	// id is read further.
	if !commitID.MatchString(p.Commit) {
		p.Commit = ""
	}
	if p.Commit != "" {
		id, err := gitx.ReadOnly(ctx, dir, "log", "-1", "--format=%H%x00%s", p.Commit, "--")
		if err != nil {
			p.Commit = ""
		} else if full, subject, ok := strings.Cut(strings.TrimSpace(id), "\x00"); ok {
			p.Commit, p.Subject = full, subject
		}
	}
	if p.Commit == "" && p.Total == 0 && p.Left == 0 {
		return nil
	}
	return &p
}

// Skip leaves out the commit a rebase, cherry-pick or revert stopped at,
// dropping its changes, and goes on with the rest.
func Skip(ctx context.Context, dir string) (proto.OperationResult, error) {
	var none proto.OperationResult
	op, err := underWay(ctx, dir, "skip")
	if err != nil {
		return none, err
	}
	var args []string
	switch op {
	case proto.OperationRebase:
		args = withRebase([]string{"rebase", "--skip"})
	case proto.OperationCherryPick, proto.OperationRevert:
		args = []string{string(op), "--skip"}
	default:
		return none, coded(proto.CodeConflict, "a "+string(op)+" has no commit to skip; continue it or abort it")
	}
	if err := checkResume(ctx, dir, op); err != nil {
		return none, err
	}
	return mayConflict(ctx, dir, args...)
}
