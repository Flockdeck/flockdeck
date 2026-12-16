package vcs

// Tags: listing them, making one on a commit, sending one to the remote and
// deleting one here or there. Names are checked as branch names are, and come
// after --end-of-options or inside a full ref.

import (
	"context"
	"os"
	"strconv"
	"strings"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// tags lists the newest proto.MaxTags tags, and says whether there are more.
func tags(ctx context.Context, dir string) ([]proto.Tag, bool, error) {
	out, err := gitx.ReadOnly(ctx, dir, "for-each-ref", "--sort=-creatordate", "--count="+strconv.Itoa(proto.MaxTags+1),
		"--format=%(refname:lstrip=2)%09%(objecttype)%09%(objectname)%09%(*objectname)%09%(contents:subject)", "refs/tags/")
	if err != nil {
		return nil, false, gitFailed(err)
	}
	list := []proto.Tag{}
	for _, l := range outputLines(out) {
		f := strings.SplitN(l, "\t", 5)
		if len(f) != 5 {
			continue
		}
		t := proto.Tag{Name: f[0], Commit: f[2]}
		if f[1] == "tag" {
			t.Annotated, t.Commit, t.Subject = true, f[3], f[4]
		}
		// A tag of a tree or a blob names no commit.
		if t.Commit == "" || (f[1] != "commit" && f[1] != "tag") {
			continue
		}
		list = append(list, t)
	}
	if len(list) > proto.MaxTags {
		return list[:proto.MaxTags], true, nil
	}
	return list, false, nil
}

// localTag checks that name is a tag that is there.
func localTag(ctx context.Context, dir, name string) error {
	if err := checkRefName(ctx, dir, "refs/tags/", name, "that is not a tag name"); err != nil {
		return err
	}
	if there, err := hasRef(ctx, dir, "refs/tags/"+name); err != nil {
		return err
	} else if !there {
		return coded(proto.CodeNotFound, "there is no tag "+name)
	}
	return nil
}

// CreateTag tags commit as name: annotated with message when there is one,
// which goes to git in a file.
func CreateTag(ctx context.Context, dir string, p proto.TagCreateParams) error {
	// An annotated tag may be signed, by a program the repository could name.
	if _, err := writesFiles(ctx, dir); err != nil {
		return err
	}
	if err := checkRefName(ctx, dir, "refs/tags/", p.Name, "that is not a tag name"); err != nil {
		return err
	}
	if there, err := hasRef(ctx, dir, "refs/tags/"+p.Name); err != nil {
		return err
	} else if there {
		return coded(proto.CodeInvalid, "a tag with this name already exists")
	}
	id, err := commitOf(ctx, dir, p.Commit)
	if err != nil {
		return err
	}
	if strings.TrimSpace(p.Message) == "" {
		return gitFailed(gitx.WriteIndex(dir, "", "tag", "--end-of-options", p.Name, id))
	}
	file, err := messageFile(p.Message)
	if err != nil {
		return err
	}
	defer os.Remove(file)
	return gitFailed(gitx.WriteIndex(dir, "", "tag", "--annotate", "--cleanup=whitespace", "--file", file, "--end-of-options", p.Name, id))
}

// PushTag sends tag name to the remote.
func PushTag(ctx context.Context, dir, name string) (proto.GitOutput, error) {
	if err := localTag(ctx, dir, name); err != nil {
		return proto.GitOutput{}, err
	}
	return network(ctx, dir, func(dir string) (string, error) { return gitx.PushTag(dir, name) })
}

// DeleteTag deletes tag name here, and with remote on the remote first, so a
// failure there leaves both as they were. Object is what the tag held, for
// RestoreTag.
func DeleteTag(ctx context.Context, dir, name string, remote bool) (proto.TagDeleted, error) {
	var res proto.TagDeleted
	if err := localTag(ctx, dir, name); err != nil {
		return res, err
	}
	out, err := gitx.ReadOnly(ctx, dir, "rev-parse", "--verify", "--quiet", "--end-of-options", "refs/tags/"+name)
	if err != nil {
		return res, gitFailed(err)
	}
	res.Object = strings.TrimSpace(out)
	if remote {
		from, err := gitx.DeleteRemoteTag(dir, name)
		if err != nil {
			return res, gitFailed(err)
		}
		res.Output = "Deleted " + name + " on " + from + "."
	}
	return res, gitFailed(gitx.WriteIndex(dir, "", "tag", "--delete", "--end-of-options", name))
}

// RestoreTag makes tag name again as it was: pointing at object, a commit for
// a plain tag or the tag object of an annotated one, which keeps its message
// and tagger as they were. It does not move a tag that is there.
func RestoreTag(ctx context.Context, dir, name, object string) error {
	if err := checkRefName(ctx, dir, "refs/tags/", name, "that is not a tag name"); err != nil {
		return err
	}
	if !fullID.MatchString(object) {
		return coded(proto.CodeInvalid, "a tag is put back by the full id it held")
	}
	// A tag object peels to its commit; anything else is not what a tag held.
	if _, err := resolveCommit(ctx, dir, object); err != nil {
		return coded(proto.CodeNotFound, "git no longer has what the tag named")
	}
	if there, err := hasRef(ctx, dir, "refs/tags/"+name); err != nil {
		return err
	} else if there {
		return coded(proto.CodeConflict, "there is a tag "+name+" already")
	}
	// The empty old value makes git refuse a tag made meanwhile.
	return gitFailed(gitx.WriteIndex(dir, "", "update-ref", "--end-of-options", "refs/tags/"+name, object, ""))
}
