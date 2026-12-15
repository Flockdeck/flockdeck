package vcs

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/proto"
)

func TestFileAtIsTheFileAsABranchOrCommitHasIt(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	git(t, work, "checkout", "-q", "-b", "side")
	write(t, work, "a.txt", "side\n")
	side := commitAll(t, work, "on side")
	git(t, work, "checkout", "-q", "main")
	write(t, work, "a.txt", "unsaved on disk\n")

	for _, ref := range []string{"side", side} {
		res, data, err := FileAt(ctx, work, "a.txt", ref)
		if err != nil || string(data) != "side\n" || res.Commit != side || res.Path != "a.txt" || res.Missing {
			t.Errorf("%s: %+v %q %v", ref, res, data, err)
		}
	}
	// A file the working copy no longer has is still read.
	if err := os.Remove(filepath.Join(work, "a.txt")); err != nil {
		t.Fatal(err)
	}
	if _, data, err := FileAt(ctx, work, "a.txt", "main"); err != nil || string(data) != "one\n" {
		t.Errorf("a file gone from disk: %q %v", data, err)
	}
}

// A review of a checkout in a subfolder lists files outside it by their
// path from the top, and reads them so.
func TestFileAtTopReadsAFileOutsideASubfolderCheckout(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "sub/in.txt", "inside\n")
	commitAll(t, work, "a subfolder")
	sub := filepath.Join(work, "sub")
	res, data, err := FileAtTop(ctx, sub, "a.txt", "main")
	if err != nil || string(data) != "one\n" || res.Path != "a.txt" || res.Missing {
		t.Errorf("outside: %+v %q %v", res, data, err)
	}
	if res, _, err := FileAtTop(ctx, sub, "sub/in.txt", "main"); err != nil || res.Missing {
		t.Errorf("inside, from the top: %+v %v", res, err)
	}
	if res, _, err := FileAt(ctx, sub, "a.txt", "main"); err != nil || !res.Missing {
		t.Errorf("a path from the checkout is not from the top: %+v %v", res, err)
	}
	for _, path := range []string{"../a.txt", ".git/config"} {
		if _, _, err := FileAtTop(ctx, sub, path, "main"); apitest.CodeOf(err) != proto.CodeInvalid {
			t.Errorf("%s: %v", path, err)
		}
	}
}

func TestFileAtSaysWhenTheCommitHasNoSuchFile(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "new.txt", "fresh\n")
	res, data, err := FileAt(ctx, work, "new.txt", "main")
	if err != nil || !res.Missing || data != nil || res.Path != "new.txt" {
		t.Errorf("%+v %q %v", res, data, err)
	}
}

func TestFileAtFollowsARenameInTheIndex(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	git(t, work, "mv", "old name.txt", "new name.txt")
	res, data, err := FileAt(ctx, work, "new name.txt", "main")
	if err != nil || res.Missing || res.Path != "old name.txt" || !strings.HasPrefix(string(data), "moved\n") {
		t.Errorf("%+v %q %v", res, data, err)
	}
}

// As a pattern, "[ab].txt" would also be a.txt.
func TestFileAtReadsThePathAsAName(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "[ab].txt", "brackets\n")
	commitAll(t, work, "brackets")
	if _, data, err := FileAt(ctx, work, "[ab].txt", "main"); err != nil || string(data) != "brackets\n" {
		t.Errorf("%q %v", data, err)
	}
}

func TestFileAtRefusals(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "dir/in.txt", "1\n")
	commitAll(t, work, "dir")
	for _, c := range []struct {
		path, ref string
		want      proto.Code
	}{
		{"a.txt", "--output=x", proto.CodeInvalid},
		{"a.txt", "main..side", proto.CodeInvalid},
		{"a.txt", "", proto.CodeInvalid},
		{"a.txt", "nowhere", proto.CodeNotFound},
		{"../a.txt", "main", proto.CodeInvalid},
		{".git/config", "main", proto.CodeInvalid},
		{"dir", "main", proto.CodeInvalid},
	} {
		_, _, err := FileAt(ctx, work, c.path, c.ref)
		code(t, err, c.want)
	}
}

func TestFileAtRefusesAFileOverTheSizeCap(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "big.txt", strings.Repeat("x", proto.MaxFileSize+1))
	commitAll(t, work, "big")
	_, _, err := FileAt(ctx, work, "big.txt", "main")
	code(t, err, proto.CodeTooLarge)
}

// A watcher may ask for a file at a commit, so no textconv driver or filter
// the repository names may run, and the bytes are those git stores.
func TestFileAtRunsNothingTheRepositoryNames(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	marker := filepath.ToSlash(filepath.Join(t.TempDir(), "ran"))
	write(t, work, ".gitattributes", "*.txt diff=x filter=x\n")
	commitAll(t, work, "attributes")
	for _, k := range []string{"diff.x.textconv", "filter.x.clean", "filter.x.smudge"} {
		git(t, work, "config", k, "echo ran >> '"+marker+"'; echo changed")
	}
	git(t, work, "mv", "old name.txt", "renamed.txt")
	// Setting up may itself run the clean filter: git re-reads a racily
	// clean file through it. Only what FileAt runs counts.
	if err := os.Remove(marker); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	for _, path := range []string{"a.txt", "renamed.txt"} {
		if _, data, err := FileAt(ctx, work, path, "main"); err != nil || strings.Contains(string(data), "changed") {
			t.Errorf("%s: %q %v", path, data, err)
		}
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("reading a file at a commit ran the repository's textconv driver or filter")
	}
}

func TestAWatchDeviceReadsAFileAtABranchOnAStream(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	srv := api.New(api.Options{})
	Register(srv, func(proto.CheckoutParams) (string, error) { return work, nil }, &gitHistory{before: map[string]string{}}, nil, nil)
	c := apitest.Connect(t, srv, context.Background(), proto.RoleWatch)
	var res proto.FileAtResult
	if e := c.Call("vcs.fileAt", proto.FileAtParams{PathParams: proto.PathParams{Path: "a.txt"}, Ref: "main"}, &res); e != nil {
		t.Fatal(e)
	}
	if res.Size != 4 || res.Stream == 0 || res.Path != "a.txt" || res.Commit == "" {
		t.Errorf("%+v", res)
	}
	var missing proto.FileAtResult
	if e := c.Call("vcs.fileAt", proto.FileAtParams{PathParams: proto.PathParams{Path: "none.txt"}, Ref: "main"}, &missing); e != nil || !missing.Missing || missing.Stream != 0 {
		t.Errorf("a missing file: %+v %v", missing, e)
	}
}

// The project is the folder the user opened: a device that can only watch
// reads no file of the repository outside it, though an Owner may, to
// compare one a review names.
func TestAWatchDeviceReadsNothingFromTheTopOutsideTheCheckout(t *testing.T) {
	t.Parallel()
	work, _ := repos(t)
	write(t, work, "sub/in.txt", "inside\n")
	commitAll(t, work, "a subfolder")
	sub := filepath.Join(work, "sub")
	srv := api.New(api.Options{})
	Register(srv, func(proto.CheckoutParams) (string, error) { return sub, nil }, &gitHistory{before: map[string]string{}}, nil, nil)
	top := func(path string) proto.FileAtParams {
		return proto.FileAtParams{PathParams: proto.PathParams{Path: path}, Ref: "main", Top: true}
	}
	watch := apitest.Connect(t, srv, context.Background(), proto.RoleWatch)
	if e := watch.Call("vcs.fileAt", top("a.txt"), nil); e == nil || e.Code != proto.CodeForbidden {
		t.Errorf("outside the checkout: %v, want forbidden", e)
	}
	var in proto.FileAtResult
	if e := watch.Call("vcs.fileAt", top("sub/in.txt"), &in); e != nil || in.Missing {
		t.Errorf("inside the checkout, from the top: %+v %v", in, e)
	}
	owner := apitest.Connect(t, srv, context.Background(), proto.RoleOwner)
	var out proto.FileAtResult
	if e := owner.Call("vcs.fileAt", top("a.txt"), &out); e != nil || out.Missing {
		t.Errorf("an Owner, outside the checkout: %+v %v", out, e)
	}
}
