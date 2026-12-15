//go:build windows

package vcs

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/internal/gitx"
	"github.com/jmwri/flockdeck/internal/heldfile"
)

// A new file another program holds open past what is waited for is not
// deleted by a discard, which says the likely cause; one held for a moment
// is deleted once it is let go.
func TestDiscardingANewFileHeldOpenSaysWhy(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "held.txt", "new\n")
	write(t, work, "brief.txt", "new\n")
	release, err := heldfile.Hold(filepath.Join(work, "held.txt"))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	brief, err := heldfile.Hold(filepath.Join(work, "brief.txt"))
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(300*time.Millisecond, brief)
	if err := Revert(ctx, work, []string{"brief.txt"}); err != nil {
		t.Fatal(err)
	}
	err = Revert(ctx, work, []string{"held.txt"})
	if err == nil || !strings.Contains(err.Error(), heldfile.Why) {
		t.Fatalf("discard gave %v", err)
	}
	if read(t, work, "held.txt") != "new\n" {
		t.Error("the held file changed")
	}
}

// git that could not put a new index in place, as when another program had
// the index open past what was waited for, is told with that likely cause.
func TestAnIndexGitCouldNotReplaceSaysWhy(t *testing.T) {
	work, _ := repos(t)
	write(t, work, "a.txt", "two\n")
	restore := gitx.Intercept(func(_ context.Context, args []string) error {
		if slices.Contains(args, "add") {
			return errors.New("fatal: unable to write new index file")
		}
		return nil
	})
	t.Cleanup(restore)
	err := Stage(ctx, work, []string{"a.txt"})
	if err == nil || !strings.Contains(err.Error(), heldfile.Why) {
		t.Fatalf("stage gave %v", err)
	}
}
