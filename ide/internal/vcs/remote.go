package vcs

import (
	"context"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// Fetch, Pull and Push run git to completion even when ctx ends: a push half
// reported is worse than one finished unheard. gitx gives them ten minutes.

func network(ctx context.Context, dir string, run func(string) (string, error)) (proto.GitOutput, error) {
	if _, err := repo(ctx, dir); err != nil {
		return proto.GitOutput{}, err
	}
	out, err := run(dir)
	if err != nil {
		return proto.GitOutput{}, gitFailed(err)
	}
	return proto.GitOutput{Output: out}, nil
}

// Fetch updates the remote-tracking branches.
func Fetch(ctx context.Context, dir string) (proto.GitOutput, error) {
	return network(ctx, dir, gitx.Fetch)
}

// Pull fast-forwards the branch from its upstream.
func Pull(ctx context.Context, dir string) (proto.GitOutput, error) {
	return network(ctx, dir, gitx.Pull)
}

// Push sends the branch to its remote, setting the upstream the first time.
// Where the repository's settings would send more than that branch, or send it
// elsewhere, it is refused with a conflict whose detail names the setting, until
// confirm repeats that detail.
func Push(ctx context.Context, dir, confirm string) (proto.GitOutput, error) {
	if _, err := repo(ctx, dir); err != nil {
		return proto.GitOutput{}, err
	}
	if risk := gitx.PushSettingsRisk(dir); risk != "" && risk != confirm {
		return proto.GitOutput{}, &proto.Error{Code: proto.CodeConflict, Message: "this push needs confirmation: " + risk, Detail: risk}
	}
	return network(ctx, dir, gitx.Push)
}

// Branches lists the local branches, most recently used first.
func Branches(ctx context.Context, dir string) (proto.BranchList, error) {
	res := proto.BranchList{Branches: []string{}}
	if _, err := repo(ctx, dir); err != nil {
		return res, err
	}
	all, err := gitx.Branches(dir)
	if err != nil {
		return res, gitFailed(err)
	}
	res.Current = gitx.CurrentBranch(dir)
	for _, b := range all {
		res.Branches = append(res.Branches, b.Name)
	}
	return res, nil
}
