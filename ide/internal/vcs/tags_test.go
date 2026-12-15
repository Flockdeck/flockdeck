package vcs

import (
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// Tags are made on a commit, listed with the commit they name, sent to the
// remote and deleted there and here.
func TestTagsAreMadeListedPushedAndDeleted(t *testing.T) {
	t.Parallel()
	work, remote := repos(t)
	first := git(t, work, "rev-parse", "HEAD")
	write(t, work, "b.txt", "b\n")
	second := commitAll(t, work, "second")
	if err := CreateTag(ctx, work, proto.TagCreateParams{Name: "v1", Commit: first}); err != nil {
		t.Fatal(err)
	}
	if err := CreateTag(ctx, work, proto.TagCreateParams{Name: "v2", Commit: second, Message: "Second release\n\n# kept as written"}); err != nil {
		t.Fatal(err)
	}
	refs, err := Refs(ctx, work)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]proto.Tag{}
	for _, tg := range refs.Tags {
		got[tg.Name] = tg
	}
	if v := got["v1"]; v.Commit != first || v.Annotated {
		t.Errorf("v1 %+v", v)
	}
	if v := got["v2"]; v.Commit != second || !v.Annotated || v.Subject != "Second release" {
		t.Errorf("v2 %+v", v)
	}
	if msg := git(t, work, "tag", "-l", "--format=%(contents)", "v2"); !strings.Contains(msg, "# kept as written") {
		t.Errorf("message %q", msg)
	}

	if _, err := PushTag(ctx, work, "v2"); err != nil {
		t.Fatal(err)
	}
	if got := git(t, remote, "rev-parse", "v2^{commit}"); got != second {
		t.Fatalf("remote v2 at %s", got)
	}
	if _, err := DeleteTag(ctx, work, "v2", true); err != nil {
		t.Fatal(err)
	}
	if out := git(t, remote, "tag", "--list"); out != "" {
		t.Errorf("remote still has %q", out)
	}
	if _, err := DeleteTag(ctx, work, "v1", false); err != nil {
		t.Fatal(err)
	}
	if out := git(t, work, "tag", "--list"); out != "" {
		t.Errorf("local still has %q", out)
	}
}

// A deleted tag says what it held, and is put back exactly from it: a plain
// tag at its commit, an annotated one as the same tag object, message and
// tagger and all.
func TestADeletedTagIsPutBackExactly(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	head := git(t, work, "rev-parse", "HEAD")
	if err := CreateTag(ctx, work, proto.TagCreateParams{Name: "plain", Commit: head}); err != nil {
		t.Fatal(err)
	}
	if err := CreateTag(ctx, work, proto.TagCreateParams{Name: "notes", Commit: head, Message: "Release notes"}); err != nil {
		t.Fatal(err)
	}
	object := git(t, work, "rev-parse", "refs/tags/notes")
	for name, held := range map[string]string{"plain": head, "notes": object} {
		gone, err := DeleteTag(ctx, work, name, false)
		if err != nil || gone.Object != held {
			t.Fatalf("%s: deleted %+v, %v; held %s", name, gone, err, held)
		}
		if err := RestoreTag(ctx, work, name, gone.Object); err != nil {
			t.Fatal(err)
		}
		if got := git(t, work, "rev-parse", "refs/tags/"+name); got != held {
			t.Errorf("%s: back at %s, held %s", name, got, held)
		}
		// One that is there is not moved.
		code(t, RestoreTag(ctx, work, name, head), proto.CodeConflict)
	}
	if msg := git(t, work, "tag", "-l", "--format=%(contents:subject)", "notes"); msg != "Release notes" {
		t.Errorf("message %q", msg)
	}
	code(t, RestoreTag(ctx, work, "x", head[:12]), proto.CodeInvalid)
	code(t, RestoreTag(ctx, work, "x", strings.Repeat("e", len(head))), proto.CodeNotFound)
}

func TestATagIsRefused(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	head := git(t, work, "rev-parse", "HEAD")
	git(t, work, "branch", "v1")
	if err := CreateTag(ctx, work, proto.TagCreateParams{Name: "taken", Commit: head}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", "-f", "HEAD", "a..b", "a b", "taken"} {
		err := CreateTag(ctx, work, proto.TagCreateParams{Name: name, Commit: head})
		code(t, err, proto.CodeInvalid)
	}
	// A branch of the same name is no tag.
	_, err := PushTag(ctx, work, "v1")
	code(t, err, proto.CodeNotFound)
	_, err = DeleteTag(ctx, work, "v1", false)
	code(t, err, proto.CodeNotFound)
	err = CreateTag(ctx, work, proto.TagCreateParams{Name: "x", Commit: "HEAD~5"})
	if err == nil {
		t.Error("a commit that is not there was tagged")
	}
	git(t, work, "config", "gpg.program", "nothing")
	err = CreateTag(ctx, work, proto.TagCreateParams{Name: "signed", Commit: head, Message: "m"})
	code(t, err, proto.CodeGit)
}
