package vcs

import (
	"runtime"
	"strings"
	"testing"
)

// On Windows git skips a path longer than 260 characters unless told it may
// use long paths, so such a file was missing from the changes.
func TestStatusListsAFileOnALongPath(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "windows" {
		t.Skip("the limit is Windows'")
	}
	work, _ := repos(t)
	long := strings.Repeat("d", 80) + "/" + strings.Repeat("e", 80) + "/" + strings.Repeat("f", 80) + "/x.txt"
	write(t, work, long, "deep\n")
	st, err := Status(ctx, "", work)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := find(st.Changes, long); !ok {
		t.Fatalf("the file on a long path is not listed: %+v", st.Changes)
	}
	if _, err := Commit(ctx, work, []string{long}, "long", ""); err != nil {
		t.Fatal(err)
	}
}
