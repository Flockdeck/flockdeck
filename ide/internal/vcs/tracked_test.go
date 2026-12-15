package vcs

import (
	"path/filepath"
	"slices"
	"testing"
)

// The files under a folder are listed relative to the checkout, from the top
// of the repository and from a subfolder project, and none from a folder that
// is not a repository.
func TestTrackedUnderListsTheFilesOfAFolder(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "sub/.flockdeck/attachments/0123456789abcdef/image-a.png", "a")
	write(t, work, "sub/.flockdeck/attachments/untracked/b.png", "b")
	write(t, work, "sub/.flockdeck/checks.json", "{}")
	git(t, work, "add", "sub/.flockdeck/attachments/0123456789abcdef", "sub/.flockdeck/checks.json")
	git(t, work, "commit", "-m", "plant")
	for dir, want := range map[string][]string{
		filepath.Join(work, "sub"): {".flockdeck/attachments/0123456789abcdef/image-a.png"},
		t.TempDir():                nil,
	} {
		got, err := TrackedUnder(ctx, dir, ".flockdeck/attachments")
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("in %s: %q %v, want %q", dir, got, err, want)
		}
	}
	if got, err := TrackedUnder(ctx, work, "sub/.flockdeck/attachments"); err != nil || len(got) != 1 {
		t.Errorf("from the top: %q %v", got, err)
	}
}
